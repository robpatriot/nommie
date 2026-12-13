import { useNavigate } from "@tanstack/react-router";
import { useId, useRef, useState } from "react";
import { useTranslations } from "use-intl";
import { toApiError } from "../api/apiError";
import { newTraceId } from "../api/traceId";
import { useServices, useUser } from "../app/services";
import controls from "../styles/controls.module.css";
import styles from "../app/page.module.css";
import homeStyles from "./HomePage.module.css";

export function HomePage() {
  const t = useTranslations("home");
  const user = useUser();

  return (
    <main className={styles.page}>
      <h1 className={styles.title}>
        {t("welcome", { name: user.displayName })}
      </h1>
      <NewGame />
    </main>
  );
}

/**
 * Creates a game and opens it. The name is sent as typed: the server's
 * rules for it are the server's, and a refusal comes back as a toast.
 */
function NewGame() {
  const t = useTranslations("home.newGame");
  const { api, toasts } = useServices();
  const navigate = useNavigate();
  const titleId = useId();
  const [name, setName] = useState("");
  const [creating, setCreating] = useState(false);
  // A second submit may come before the disabled button is drawn.
  const busy = useRef(false);

  const create = async () => {
    if (busy.current) return;
    busy.current = true;
    setCreating(true);
    try {
      const response = await api.game.createGame({ name });
      await navigate({
        to: "/games/$gameId",
        params: { gameId: String(response.gameId) },
      });
    } catch (reason) {
      const error = toApiError(reason, newTraceId());
      // Signed out: the session reacts, and says so itself.
      if (error.code !== "UNAUTHENTICATED") {
        toasts.showError(error);
      }
      busy.current = false;
      setCreating(false);
    }
  };

  return (
    <section className={homeStyles.newGame} aria-labelledby={titleId}>
      <h2 id={titleId} className={homeStyles.heading}>
        {t("title")}
      </h2>
      <form
        className={homeStyles.form}
        onSubmit={(event) => {
          event.preventDefault();
          void create();
        }}
      >
        <label className={homeStyles.field}>
          <span>{t("name")}</span>
          <input
            type="text"
            value={name}
            onChange={(event) => {
              setName(event.target.value);
            }}
          />
        </label>
        <button type="submit" className={controls.button} disabled={creating}>
          {creating ? t("creating") : t("create")}
        </button>
      </form>
    </section>
  );
}
