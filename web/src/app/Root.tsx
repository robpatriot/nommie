import { Outlet } from "@tanstack/react-router";
import { useTranslations } from "use-intl";
import { useKeyboardFollowed } from "./focus";
import { Header } from "./Header";
import { Outdated } from "./Outdated";
import { PageFrame } from "./PageFrame";
import { useServices, useSession } from "./services";
import { SignInView } from "./SignInView";
import { StartFailed } from "./StartFailed";
import styles from "./page.module.css";

/**
 * Every address passes through here. Pages are shown only to someone signed
 * in; anyone else sees sign-in in their place. A page the server has refused
 * as too old shows only the screen that asks for a reload.
 */
export function Root() {
  const t = useTranslations();
  const { reload, session } = useServices();
  const state = useSession();
  useKeyboardFollowed();

  switch (state.status) {
    case "loading":
      return <p className={styles.page}>{t("loading")}</p>;
    case "failed":
      return (
        <StartFailed
          error={state.error}
          retrying={state.retrying}
          onRetry={() => void session.load()}
        />
      );
    case "outdated":
      return <Outdated onReload={reload} />;
    case "signedOut":
      return <SignInView />;
    case "signedIn":
      return (
        <div className={styles.app}>
          <Header />
          <PageFrame>
            <Outlet />
          </PageFrame>
        </div>
      );
  }
}
