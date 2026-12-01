package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/cristiangirlea/ada-os/internal/api"
)

// defaultDNSBase is the DNS provider's API; a constructor argument, so tests use a fake.
const defaultDNSBase = "https://api.cloudflare.com/client/v4"

// dnsClient lists, creates and deletes the challenge TXT record of one host on one zone, and
// makes no other call: each call checks the name, the type and the zone before it is sent.
type dnsClient struct {
	base, zone, host, token string
	client                  *http.Client
}

type txtRecord struct{ ID, Value string }

// dnsError is a failed call, its text stripped of the token and any Authorization header.
type dnsError struct {
	op       string
	status   int
	notFound bool
	detail   string
}

func (e *dnsError) Error() string {
	if e.status == 0 {
		return "dns " + e.op + ": " + e.detail
	}
	return fmt.Sprintf("dns %s: HTTP %d: %s", e.op, e.status, e.detail)
}

func (c *dnsClient) recordName() string { return "_acme-challenge." + c.host }

// check refuses a call that is not about the configured host's challenge record on the configured zone.
func (c *dnsClient) check(op, name string) error {
	if c.host == "" || name != c.recordName() || !api.ValidZoneID(c.zone) {
		return &dnsError{op: op, detail: "refused: only the challenge TXT record of the configured host and zone may be changed"}
	}
	return nil
}

var recordID = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// authHeader matches an Authorization header or a bearer credential in a provider's message.
var authHeader = regexp.MustCompile(`(?i)(authorization\s*:?\s*)?bearer\s+\S+|authorization\s*:?\s*\S*`)

// scrub strips the token and anything shaped like an Authorization header from text.
func (c *dnsClient) scrub(text string) string {
	if c.token != "" {
		text = strings.ReplaceAll(text, c.token, "[redacted]")
	}
	return authHeader.ReplaceAllString(text, "[redacted]")
}

func (c *dnsClient) records() string {
	return strings.TrimSuffix(c.base, "/") + "/zones/" + c.zone + "/dns_records"
}

type dnsReply struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
}

// call sends one request and decodes the provider's envelope; a failure is a scrubbed dnsError.
func (c *dnsClient) call(ctx context.Context, op, method, target string, body any) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, &dnsError{op: op, detail: "the request could not be made"}
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// A redirect would carry the header to a path check never saw: it is a failure instead.
	client := *c.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		// A transport error names the URL, which holds no secret, and never the header.
		return nil, &dnsError{op: op, detail: c.scrub(err.Error())}
	}
	defer resp.Body.Close()
	var reply dnsReply
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reply)
	if resp.StatusCode/100 != 2 || decodeErr != nil || !reply.Success {
		e := &dnsError{op: op, status: resp.StatusCode, notFound: resp.StatusCode == http.StatusNotFound, detail: "the provider refused the call"}
		if len(reply.Errors) > 0 {
			parts := []string{}
			for _, m := range reply.Errors {
				parts = append(parts, fmt.Sprintf("%d %s", m.Code, m.Message))
				// The provider's code for a record that does not exist.
				if m.Code == 81044 {
					e.notFound = true
				}
			}
			e.detail = c.scrub(strings.Join(parts, "; "))
		}
		if len(e.detail) > 300 {
			e.detail = e.detail[:300]
		}
		return nil, e
	}
	return reply.Result, nil
}

// list is the TXT records at name, their values unquoted.
func (c *dnsClient) list(ctx context.Context, name string) ([]txtRecord, error) {
	if err := c.check("list", name); err != nil {
		return nil, err
	}
	q := url.Values{"type": {"TXT"}, "name": {name}}
	result, err := c.call(ctx, "list", http.MethodGet, c.records()+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(result, &rows); err != nil {
		return nil, &dnsError{op: "list", detail: "the listing could not be read"}
	}
	out := []txtRecord{}
	for _, r := range rows {
		if r.Type != "TXT" || r.Name != name {
			continue
		}
		out = append(out, txtRecord{ID: r.ID, Value: unquoteTXT(r.Content)})
	}
	return out, nil
}

// unquoteTXT is a TXT record's value without the quotes the provider may show it in.
func unquoteTXT(content string) string {
	if len(content) >= 2 && content[0] == '"' && content[len(content)-1] == '"' {
		return content[1 : len(content)-1]
	}
	return content
}

// create adds the TXT record and returns its id.
func (c *dnsClient) create(ctx context.Context, name, value string) (string, error) {
	if err := c.check("create", name); err != nil {
		return "", err
	}
	result, err := c.call(ctx, "create", http.MethodPost, c.records(), map[string]any{"type": "TXT", "name": name, "content": value, "ttl": 60})
	if err != nil {
		return "", err
	}
	var row struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(result, &row); err != nil || !recordID.MatchString(row.ID) {
		return "", &dnsError{op: "create", detail: "the created record's id could not be read"}
	}
	return row.ID, nil
}

// remove deletes the record id at name; a record already gone counts as deleted.
func (c *dnsClient) remove(ctx context.Context, name, id string) error {
	if err := c.check("delete", name); err != nil {
		return err
	}
	if !recordID.MatchString(id) {
		return &dnsError{op: "delete", detail: "refused: the record id is malformed"}
	}
	_, err := c.call(ctx, "delete", http.MethodDelete, c.records()+"/"+id, nil)
	if e, ok := errors.AsType[*dnsError](err); ok && e.notFound {
		return nil
	}
	return err
}
