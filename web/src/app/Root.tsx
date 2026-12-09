import { Outlet } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { Header } from "./Header";
import { useSession } from "./services";
import { SignInView } from "./SignInView";
import { StartFailed } from "./StartFailed";
import styles from "./page.module.css";

/**
 * Every address passes through here. Pages are shown only to someone signed
 * in; anyone else sees sign-in in their place.
 */
export function Root() {
  const t = useTranslations();
  const state = useSession();

  switch (state.status) {
    case "loading":
      return <p className={styles.page}>{t("loading")}</p>;
    case "failed":
      return <StartFailed error={state.error} />;
    case "signedOut":
      return <SignInView />;
    case "signedIn":
      return (
        <div className={styles.app}>
          <Header />
          <Outlet />
        </div>
      );
  }
}
