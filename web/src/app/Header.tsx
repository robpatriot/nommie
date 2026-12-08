import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { useTranslations } from "use-intl";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import controls from "../styles/controls.module.css";
import { useServices, useUser } from "./services";
import styles from "./Header.module.css";

export function Header() {
  const t = useTranslations();
  const user = useUser();
  const { session, signOut, toasts } = useServices();
  const [signingOut, setSigningOut] = useState(false);

  const onSignOut = async () => {
    setSigningOut(true);
    try {
      await signOut();
      session.signedOut();
    } catch (reason) {
      toasts.showError(toApiError(reason, newTraceId()));
      setSigningOut(false);
    }
  };

  return (
    <header className={styles.header}>
      <Link to="/" className={styles.brand}>
        {t("app.name")}
      </Link>
      <span className={styles.user}>{user.displayName}</span>
      <button
        type="button"
        className={controls.quiet}
        disabled={signingOut}
        onClick={() => void onSignOut()}
      >
        {signingOut ? t("header.signingOut") : t("header.signOut")}
      </button>
    </header>
  );
}
