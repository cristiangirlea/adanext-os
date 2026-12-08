//go:build fakeengine

// A local peer with deliberately malformed handshake and HTTP replies.
package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type listener interface {
	accept() (io.ReadWriteCloser, error)
	close() error
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: fakeendpoint address token-file mode")
		os.Exit(2)
	}
	if err := serve(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serve(address, token, mode string) error {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	if err := os.WriteFile(token, key, 0600); err != nil {
		return err
	}
	l, err := listen(address, mode == "stalled" || mode == "duplex" || mode == "busy")
	if err != nil {
		return err
	}
	defer l.close()
	fmt.Println("ready")
	for count := 1; ; count++ {
		conn, err := l.accept()
		if err != nil {
			return err
		}
		if mode == "busy" && count == 1 {
			fmt.Println("busy")
			time.Sleep(300 * time.Millisecond)
		} else {
			respond(conn, key, mode, count)
		}
		conn.Close()
		if mode == "stalled" {
			fmt.Println("rearmed")
		}
	}
}

func respond(conn io.ReadWriter, key []byte, mode string, count int) {
	input := bufio.NewReaderSize(conn, 256)
	if mode == "duplex" {
		if b, err := input.ReadByte(); err == nil {
			conn.Write([]byte{b})
			waitForClose(input, "HTTP")
		}
		return
	}
	line, err := input.ReadSlice('\n')
	if err != nil {
		fmt.Println("closed without nonce")
		return
	}
	nonce, err := hex.DecodeString(strings.TrimSuffix(strings.TrimPrefix(string(line), "ADANEXT1 "), "\n"))
	if err != nil || len(nonce) != 32 || !strings.HasPrefix(string(line), "ADANEXT1 ") {
		fmt.Println("invalid nonce")
		return
	}
	switch {
	case mode == "stalled" && count == 1:
		waitForClose(input, "HTTP")
		return
	case mode == "malformed":
		io.WriteString(conn, strings.Repeat("\xe1", 64)+"\n")
		waitForClose(input, "HTTP")
		return
	case mode == "wrong":
		nonce[0] ^= 1
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("adanext-endpoint-v1"))
	mac.Write(nonce)
	fmt.Fprintf(conn, "%x\n", mac.Sum(nil))
	if mode == "wrong" {
		waitForClose(input, "HTTP")
		return
	}
	req, err := http.ReadRequest(input)
	if err != nil {
		return
	}
	defer req.Body.Close()
	switch mode {
	case "hangup":
		io.Copy(io.Discard, req.Body)
		fmt.Println("closed after HTTP request")
	case "object":
		reply(conn, "200 OK", "{}", "")
	case "answers":
		answer(conn, input, req)
	case "stream":
		stream(conn, req, count)
	case "backoff":
		switch {
		case count == 1:
			reply(conn, "429 Too Many Requests", `{"error":"too_many_streams"}`, "")
		case count > 7:
			reply(conn, "200 OK", "retry: 7\n\n", "")
		default:
			reply(conn, "200 OK", "", "")
		}
	default:
		reply(conn, "200 OK", "[]", "")
	}
}

func waitForClose(input *bufio.Reader, phase string) {
	if _, err := input.ReadByte(); err != nil {
		fmt.Println("closed without " + phase)
	} else {
		fmt.Println("unexpected " + phase)
	}
}

func reply(out io.Writer, status, body, extraHeaders string) {
	fmt.Fprintf(out, "HTTP/1.1 %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n%s\r\n%s",
		status, len(body), extraHeaders, body)
}

func answer(out io.Writer, input *bufio.Reader, req *http.Request) {
	switch req.URL.Path {
	case "/length":
		reply(out, "200 OK", "[42]", "")
	case "/chunked":
		io.WriteString(out, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n2;test=yes\r\n[4\r\n2\r\n2]\r\n0\r\nX-End: yes\r\n\r\n")
	case "/short-length":
		io.WriteString(out, "HTTP/1.1 200 OK\r\nContent-Length: 4\r\n\r\n[4")
	case "/short-chunked":
		io.WriteString(out, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n4\r\n[4")
	case "/huge-headers":
		reply(out, "200 OK", "[]", "X-Huge: "+strings.Repeat("x", 64*1024)+"\r\n")
	case "/invalid-json":
		reply(out, "200 OK", "invalid", "")
	case "/invalid-json-string":
		reply(out, "200 OK", "\"raw\tcharacter\"", "")
	case "/empty":
		reply(out, "204 No Content", "", "")
	case "/inspect":
		body, _ := io.ReadAll(req.Body)
		response, _ := json.Marshal(map[string]string{
			"host": req.Host, "connection": req.Header.Get("Connection"), "accept": req.Header.Get("Accept"),
			"type": req.Header.Get("Content-Type"), "length": fmt.Sprint(req.ContentLength),
			"revision": req.Header.Get("If-Match"), "key": req.Header.Get("Idempotency-Key"), "body": string(body),
		})
		reply(out, "200 OK", string(response), "")
	case "/refusal":
		reply(out, "409 Conflict", `{"error":"busy","message":"try later","request_id":"trace","running":2,"path":"foo","extra":3}`, "")
	case "/bad-refusal":
		io.WriteString(out, "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 10\r\n\r\n{")
	case "/http-stall":
		io.WriteString(out, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n[")
		if _, err := input.ReadByte(); err != nil {
			fmt.Println("HTTP peer closed")
		}
	case "/v1/tasks/t/checks/c/log":
		io.WriteString(out, "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: 13\r\nX-Ada-Truncated: true\r\n\r\nfirst\nsecond\n")
	default:
		reply(out, "404 Not Found", `{"error":"unknown_fixture_route"}`, "")
	}
}

func stream(out io.Writer, req *http.Request, count int) {
	fmt.Printf("stream %s [%s]\n", req.URL.RequestURI(), req.Header.Get("Last-Event-ID"))
	if req.Header.Get("Accept") != "text/event-stream" {
		reply(out, "400 Bad Request", `{"error":"wrong_accept"}`, "")
		return
	}
	switch count {
	case 1:
		io.WriteString(out, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		chunk(out, "retry: 20\r\nid: 1\r\nevent: accepted\r\ndata: \"caf\xc3")
		chunk(out, "\xa9\"\r\n\r\nid: 2\nevent: progress\ndata: half\n\n")
		// Drop the stream mid-response to exercise resumption.
	case 2:
		reply(out, "200 OK", "event: cursor_ahead\ndata: {\"last_sequence\":1}\n\n", "")
	default:
		reply(out, "200 OK", "id: 1\nevent: accepted\ndata: true\n\n", "")
	}
}

func chunk(out io.Writer, body string) {
	fmt.Fprintf(out, "%x\r\n%s\r\n", len(body), body)
}
