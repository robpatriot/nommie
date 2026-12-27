import { useLocation, useMatchRoute } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { parseGameId } from "../game/gameId";
import controls from "../styles/controls.module.css";
import { DealtHands } from "./DealtHands";
import styles from "./SignInView.module.css";
import { signInFailure, signInHref } from "./signIn";

/**
 * Shown in place of any page to someone signed out, so that the address stays
 * the one they came to and sign-in returns them there.
 */
export function SignInView() {
  const t = useTranslations();
  const { pathname, searchStr } = useLocation();
  const matchRoute = useMatchRoute();
  const failure = signInFailure(searchStr);
  const game = matchRoute({ to: "/games/$gameId" });
  const toGame = game !== false && parseGameId(game.gameId) !== null;

  return (
    <main className={styles.page}>
      <DealtHands />
      <div className={styles.panel}>
        <h1 className={styles.title}>{t("app.name")}</h1>
        {failure && (
          <p role="alert" className={styles.alert}>
            {t(`signIn.failed.${failure}`)}
          </p>
        )}
        <p className={styles.greeting}>{t("signIn.prompt")}</p>
        <p className={styles.line}>
          {toGame ? t("signIn.game") : t("signIn.line")}
        </p>
        <a className={controls.button} href={signInHref(pathname, searchStr)}>
          {t("signIn.button")}
        </a>
      </div>
    </main>
  );
}
