import { useEffect, useState } from "react";
import type { AdaClient, Notice, NoticeKind, NoticeStep, SignedInAccount } from "../client/api";

// The certificate's notices (M4b.8): the shell-wide banner, the list the Network access settings
// show, and the one-minute reads behind the banner. The desktop reads GET /v1/listener; the
// owner's browser reads GET /v1/account as a poll, which leaves the session's idle time alone.

export const noticePollMs = 60_000;

const kindText: Record<NoticeKind, string> = {
  renewal_failed: "Certificate renewal failed",
  expiry_warning: "The certificate expires soon",
  token_refused: "The DNS token was refused",
  foreign_record: "An unknown challenge record was left in place",
  cleanup_pending: "A challenge record is still to be removed",
};
const stepText: Record<NoticeStep, string> = {
  "": "",
  token: "reading the DNS token",
  account: "the certificate account",
  order: "ordering the certificate",
  dns_create: "creating the DNS record",
  propagation: "waiting for the DNS record",
  validation: "validation",
  finalize: "finishing the certificate",
  install: "installing the certificate",
  cleanup: "removing the DNS record",
};
// The kinds the desktop's banner shows; the others wait in the settings.
const desktopBannerKinds = new Set<NoticeKind>(["renewal_failed", "expiry_warning", "token_refused"]);

export function When({ iso }: { iso: string }) {
  const date = new Date(iso);
  return <time dateTime={iso}>{Number.isNaN(date.getTime()) ? iso : date.toLocaleString()}</time>;
}

function NoticeItem({ notice, step }: { notice: Notice; step: boolean }) {
  const kind = kindText[notice.kind] ?? notice.kind;
  const at = step ? stepText[notice.step] ?? notice.step : "";
  return (
    <li data-kind={notice.kind}>
      <strong>{kind}.</strong> {notice.message}
      {at !== "" && <> Step: {at}.</>}
      {notice.next_retry !== "" && (
        <>
          {" "}
          Next try <When iso={notice.next_retry} />.
        </>
      )}
    </li>
  );
}

export function NoticeList({ notices }: { notices: Notice[] }) {
  if (notices.length === 0) return <p className="empty">No notices.</p>;
  return (
    <ul className="notice-list" aria-label="Issuance notices">
      {notices.map((n) => (
        <NoticeItem key={n.id} notice={n} step />
      ))}
    </ul>
  );
}

export function NoticeBanner({ notices }: { notices: Notice[] }) {
  if (notices.length === 0) return null;
  return (
    <aside className="notice-banner" aria-label="Certificate notices">
      <ul>
        {notices.map((n) => (
          <NoticeItem key={n.id} notice={n} step={false} />
        ))}
      </ul>
    </aside>
  );
}

// The notices the shell's banner shows. A failed read keeps the last answer: the banner is a
// reminder, and the settings show the full state.
export function useShellNotices(client: AdaClient, account?: SignedInAccount): Notice[] {
  const browser = client.channel === "network";
  const owner = account?.owner === true;
  const [notices, setNotices] = useState<Notice[]>(() => (browser && owner ? (account?.notices ?? []) : []));

  const editor = client.channel === "editor";
  useEffect(() => {
    // adad answers [] to anyone but the owner; the other accounts don't poll at all. The editor
    // offers no listener, so its banner reads nothing.
    if ((browser && !owner) || editor) return;
    let live = true;
    const read = () => {
      const answer = browser
        ? client.pollAccount().then((a) => (a.owner ? (a.notices ?? []) : []))
        : client.listener().then((s) => (s.issuance?.notices ?? []).filter((n) => desktopBannerKinds.has(n.kind)));
      answer.then(
        (next) => {
          if (live) setNotices(next);
        },
        () => {},
      );
    };
    // The browser already holds the sign-in's answer; the desktop reads at start.
    if (!browser) read();
    const timer = setInterval(read, noticePollMs);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [client, browser, owner, editor]);

  return notices;
}
