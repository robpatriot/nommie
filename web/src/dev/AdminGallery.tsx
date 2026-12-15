import {
  createMemoryHistory,
  RouterContextProvider,
} from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { IntlProvider } from "use-intl";
import { AdminFrame } from "../admin/AdminPage";
import { AdminsOnly } from "../admin/AdminsOnly";
import { AuditRow } from "../admin/AuditRow";
import { accountOf, UserRow, type Account } from "../admin/UserRow";
import { createAppRouter } from "../app/router";
import { AuditAction } from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import { LOCALES, pickLocale, type Locale } from "../i18n/locale";
import { MESSAGES } from "../i18n/messages";
import { anAdminUser, anAuditEntry } from "../test/admin";
import { aUser } from "../test/fakeServer";
import rows from "../admin/rows.module.css";
import search from "../lobby/LobbyPage.module.css";
import own from "./HistoryGallery.module.css";
import styles from "./TableGallery.module.css";

/** The widths the screens are shown at. */
const WIDTHS = [320, 480, 900, 1280] as const;

/** The viewer's user id: Ada's in the fixtures. */
const VIEWER = 1n;

const ACCOUNTS: readonly Account[] = [
  anAdminUser({
    id: 1n,
    displayName: "Ada",
    admin: true,
    email: "ada@example.test",
  }),
  anAdminUser({
    id: 4n,
    displayName: "Sam",
    admin: true,
    email: "sam@example.test",
  }),
  anAdminUser({ id: 2n, displayName: "Kim", email: "kim@example.test" }),
  anAdminUser({
    id: 123456789n,
    displayName: "Maximiliana Wolfeschlegelsteinhausen-Featherstonehaugh",
    email:
      "maximiliana.wolfeschlegelsteinhausen-featherstonehaugh@a-very-long-domain.example.test",
  }),
]
  .map(accountOf)
  .filter((account) => account !== null);

const ADA = aUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = aUser({ id: 2n, displayName: "Kim", admin: false });

const ENTRIES = [
  anAuditEntry({
    id: 5n,
    action: AuditAction.REVOKE_ADMIN,
    actor: ADA,
    target: KIM,
  }),
  anAuditEntry({
    id: 4n,
    action: AuditAction.GRANT_ADMIN,
    actor: ADA,
    target: KIM,
  }),
  anAuditEntry({
    id: 3n,
    action: AuditAction.DELETE_GAME,
    actor: ADA,
    target: null,
    gameId: 42n,
    gameName: "Friday game",
    gamePhase: Phase.PLAYING,
  }),
  anAuditEntry({
    id: 2n,
    action: AuditAction.BOOTSTRAP_ADMIN,
    actor: null,
    target: ADA,
  }),
  anAuditEntry({
    id: 1n,
    action: AuditAction.UNSPECIFIED,
    actor: ADA,
    target: KIM,
  }),
];

interface AdminFixture {
  readonly id: string;
  readonly view: () => ReactNode;
}

const FIXTURES: readonly AdminFixture[] = [
  {
    id: "users",
    view: () => (
      <AdminFrame section="users">
        <input
          type="search"
          className={search.search}
          aria-label="Search"
          placeholder="Search by name or email"
          readOnly
        />
        <ul className={rows.list}>
          {ACCOUNTS.map((account) => (
            <li key={String(account.user.id)}>
              <UserRow
                account={account}
                self={account.user.id === VIEWER}
                disabled={false}
                onAction={() => undefined}
              />
            </li>
          ))}
        </ul>
      </AdminFrame>
    ),
  },
  {
    id: "audit log",
    view: () => (
      <AdminFrame section="audit">
        <ul className={rows.list}>
          {ENTRIES.map((entry) => (
            <li key={String(entry.id)} className={rows.row}>
              <AuditRow entry={entry} />
            </li>
          ))}
        </ul>
      </AdminFrame>
    ),
  },
  { id: "not an admin", view: () => <AdminsOnly /> },
];

/**
 * The admin screens, in each fixture, at several widths, with no server
 * and no sign-in. Only development builds have it, at `/dev/admin`.
 * `?fixture=<id>&width=<px>` shows one alone, for a screenshot; `&locale=`
 * chooses the language, and `&theme=` and `&scheme=` the look.
 */
export function AdminGallery({ search: query }: { search: string }) {
  const params = new URLSearchParams(query);
  const requested = params.get("locale");
  const [locale, setLocale] = useState<Locale>(() =>
    pickLocale(requested ? [requested] : navigator.languages),
  );
  const [fixtureId, setFixtureId] = useState(
    () => params.get("fixture") ?? FIXTURES[0]?.id,
  );
  // The screens' links need a router; this one's address is kept in memory.
  const [router] = useState(() => createAppRouter(createMemoryHistory()));
  const fixture = FIXTURES.find((each) => each.id === fixtureId) ?? FIXTURES[0];
  if (!fixture) return null;

  const width = Number(params.get("width"));
  const shown = (frameWidth: number) => (
    <div style={{ width: frameWidth, overflow: "auto" }}>
      <div className={own.frame}>{fixture.view()}</div>
    </div>
  );

  return (
    <RouterContextProvider router={router}>
      <IntlProvider locale={locale} messages={MESSAGES[locale]}>
        {width > 0 ? (
          shown(width)
        ) : (
          <main className={styles.gallery}>
            <h1>Admin gallery</h1>
            <div className={styles.controls}>
              <label>
                Situation{" "}
                <select
                  value={fixture.id}
                  onChange={(event) => {
                    setFixtureId(event.target.value);
                  }}
                >
                  {FIXTURES.map((each) => (
                    <option key={each.id} value={each.id}>
                      {each.id}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                Language{" "}
                <select
                  value={locale}
                  onChange={(event) => {
                    setLocale(pickLocale([event.target.value]));
                  }}
                >
                  {LOCALES.map((each) => (
                    <option key={each} value={each}>
                      {each}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            {WIDTHS.map((frameWidth) => (
              <figure key={frameWidth}>
                <figcaption>{frameWidth}</figcaption>
                {shown(frameWidth)}
              </figure>
            ))}
          </main>
        )}
      </IntlProvider>
    </RouterContextProvider>
  );
}
