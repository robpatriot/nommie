import { Link, useMatchRoute, useParams } from "@tanstack/react-router";
import { useCallback, useRef, useState, type RefObject } from "react";
import { useTranslations } from "use-intl";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { parseGameId } from "../game/gameId";
import { Disclosure } from "./Disclosure";
import { initials } from "./initials";
import { useServices, useUser, useWaitingGames } from "./services";
import { useFits } from "./useFits";
import styles from "./Header.module.css";

type Menu = "brand" | "account";

/**
 * The header of every page shown to someone signed in: the brand's menu
 * and the trail at the left, "Next Game" and the account menu at the
 * right. What shows gives way by the room the row has, at no set width:
 * the trail first, then the word beside the brand's mark, then the words
 * of "Next Game", whose arrow and count stay.
 */
export function Header() {
  // At most one menu is open: opening one closes the other.
  const [menu, setMenu] = useState<Menu | null>(null);
  const setBrand = useCallback((open: boolean) => {
    setMenu((current) => opened(current, "brand", open));
  }, []);
  const setAccount = useCallback((open: boolean) => {
    setMenu((current) => opened(current, "account", open));
  }, []);
  // The game whose room is on screen, if any.
  const { gameId } = useParams({ strict: false });
  const onScreen = gameId === undefined ? null : parseGameId(gameId);
  const matchRoute = useMatchRoute();
  const t = useTranslations("header");
  const trailBox = useRef<HTMLDivElement>(null);
  let here: string | null = null;
  if (onScreen !== null) {
    here = t("trail.game", { id: String(onScreen) });
  } else if (matchRoute({ to: "/settings" }) !== false) {
    here = t("settings");
  } else if (matchRoute({ to: "/history" }) !== false) {
    here = t("history");
  } else if (matchRoute({ to: "/stats" }) !== false) {
    here = t("stats");
  } else if (matchRoute({ to: "/guide" }) !== false) {
    here = t("brand.guide");
  } else if (
    matchRoute({ to: "/admin/users" }) !== false ||
    matchRoute({ to: "/admin/audit" }) !== false ||
    matchRoute({ to: "/admin/deploys" }) !== false
  ) {
    here = t("brand.admin");
  }

  return (
    <header className={styles.header}>
      <div className={styles.row}>
        <BrandMenu open={menu === "brand"} onOpenChange={setBrand} />
        <div ref={trailBox} className={styles.trailBox}>
          {here !== null && <Trail here={here} box={trailBox} />}
        </div>
        <NextGame onScreen={onScreen} />
        <AccountMenu open={menu === "account"} onOpenChange={setAccount} />
      </div>
    </header>
  );
}

function opened(current: Menu | null, which: Menu, open: boolean) {
  if (open) return which;
  return current === which ? null : current;
}

function BrandMenu({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations();
  const user = useUser();

  return (
    <Disclosure
      open={open}
      onOpenChange={onOpenChange}
      className={styles.brandMenu}
      buttonClassName={styles.brand}
      panelClassName={[styles.panel, styles.panelStart].join(" ")}
      label={t("header.brand.menu")}
      button={
        <>
          <span className={styles.mark} aria-hidden="true">
            🃏
          </span>
          <span className={styles.wordBox} aria-hidden="true">
            <span>{t("app.name")}</span>
          </span>
          <span className={styles.caret} data-open={open} aria-hidden="true">
            ▼
          </span>
        </>
      }
    >
      {(close) => (
        <ul className={styles.items}>
          <li>
            <Link
              to="/"
              activeOptions={{ exact: true }}
              className={styles.item}
              onClick={close}
            >
              {t("header.brand.lobby")}
            </Link>
          </li>
          <li>
            <Link to="/guide" className={styles.item} onClick={close}>
              {t("header.brand.guide")}
            </Link>
          </li>
          <li>
            <Link to="/history" className={styles.item} onClick={close}>
              {t("header.history")}
            </Link>
          </li>
          <li>
            <Link to="/stats" className={styles.item} onClick={close}>
              {t("header.stats")}
            </Link>
          </li>
          {user.admin && (
            <li>
              {/* Current at every address under /admin; the route leads on to the users. */}
              <Link to="/admin" className={styles.item} onClick={close}>
                {t("header.brand.admin")}
              </Link>
            </li>
          )}
        </ul>
      )}
    </Disclosure>
  );
}

/**
 * "Lobby / Game 12" in the game room, "Lobby / Settings" in the settings,
 * "Lobby / History" in the history, "Lobby / Stats" on the stats page,
 * "Lobby / Guide" in the guide,
 * "Lobby / Admin" on the admin pages. Where it does not fit its box, the
 * wrap hides it from the eye, and a measurement makes it inert and hidden
 * from assistive technology, so Tab and screen readers pass it by.
 */
function Trail({
  here,
  box,
}: {
  here: string;
  box: RefObject<HTMLElement | null>;
}) {
  const t = useTranslations("header");
  const nav = useRef<HTMLElement>(null);
  const fits = useFits(box, nav);

  return (
    <nav
      ref={nav}
      className={styles.trail}
      aria-label={t("trail.label")}
      {...(fits ? {} : { inert: true, "aria-hidden": true })}
    >
      <Link to="/" className={styles.crumb}>
        {t("brand.lobby")}
      </Link>
      <span aria-hidden="true">/</span>
      <span className={styles.here} aria-current="page">
        {here}
      </span>
    </nav>
  );
}

/**
 * A link to the first game waiting on the person, less the one on screen,
 * with how many wait in a badge. The badge shows "1" too, so the button
 * keeps its shape. Its words are "Next Game" or "Next", the widest that
 * fits: both lie in one cell, the longer above, and each is hidden by
 * wrapping out of its one-line box when the cell is narrower than it.
 */
function NextGame({ onScreen }: { onScreen: bigint | null }) {
  const waiting = useWaitingGames().filter((id) => id !== onScreen);
  const [next] = waiting;
  if (next === undefined) return null;
  return <NextGameLink gameId={next} waiting={waiting.length} />;
}

/** The link "Next Game" draws, to `gameId`, with `waiting` in its badge. */
export function NextGameLink({
  gameId,
  waiting,
}: {
  gameId: bigint;
  waiting: number;
}) {
  const t = useTranslations("header.nextGame");
  const count = String(waiting);

  return (
    <Link
      to="/games/$gameId"
      params={{ gameId: String(gameId) }}
      className={styles.next}
      aria-label={t("spoken", { count })}
    >
      <span aria-hidden="true">▶</span>
      <span className={styles.nextWords} aria-hidden="true">
        <span className={styles.fit}>
          <span>{t("short")}</span>
        </span>
        <span className={styles.fit}>
          <span className={styles.long}>{t("long")}</span>
        </span>
      </span>
      <span className={styles.badge} aria-hidden="true">
        {count}
      </span>
    </Link>
  );
}

/**
 * The account button and its menu. The menu holds the sign-out's state,
 * not its button, which unmounts whenever the panel closes: closed and
 * opened again while signing out, it still reads "Signing out…" and is
 * still disabled. The menu stays open on "Sign out", so that this shows;
 * once the session has ended the person sees sign-in in place of the page.
 */
function AccountMenu({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useTranslations("header");
  const user = useUser();
  const { session, signOut, toasts } = useServices();
  const [signingOut, setSigningOut] = useState(false);
  // A second press may come before the disabled button is drawn.
  const busy = useRef(false);

  const onSignOut = async () => {
    if (busy.current) return;
    busy.current = true;
    setSigningOut(true);
    try {
      await signOut();
      session.signedOut();
    } catch (reason) {
      toasts.showError(toApiError(reason, newTraceId()));
      busy.current = false;
      setSigningOut(false);
    }
  };

  return (
    <Disclosure
      open={open}
      onOpenChange={onOpenChange}
      className={styles.accountMenu}
      buttonClassName={
        user.admin ? [styles.account, styles.admin].join(" ") : styles.account
      }
      panelClassName={[styles.panel, styles.panelEnd].join(" ")}
      label={t("account.menu", { name: user.displayName })}
      button={<span aria-hidden="true">{initials(user.displayName)}</span>}
    >
      {(close) => (
        <>
          <p className={styles.signedInAs}>{t("account.signedInAs")}</p>
          <p className={styles.name}>{user.displayName}</p>
          <Link to="/settings" className={styles.item} onClick={close}>
            {t("settings")}
          </Link>
          <button
            type="button"
            className={styles.item}
            disabled={signingOut}
            onClick={() => void onSignOut()}
          >
            {signingOut ? t("signingOut") : t("signOut")}
          </button>
        </>
      )}
    </Disclosure>
  );
}
