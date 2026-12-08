import { useId, useState } from "react";
import { useTranslations } from "use-intl";
import type { ApiError } from "../api/apiError";
import { useConnectivity } from "../app/services";
import { ErrorDetails } from "../errors/ErrorDetails";
import controls from "../styles/controls.module.css";
import styles from "./ConnectionIndicator.module.css";

/**
 * Shown while the page has had no working connection for a while, and gone
 * by itself when it has one again. Stream failures raise no toast: this is
 * where they are reported, with the latest failure's message and trace id
 * behind a button.
 */
export function ConnectionIndicator() {
  const { reconnecting, failure } = useConnectivity();
  return reconnecting ? <Reconnecting failure={failure} /> : null;
}

function Reconnecting({ failure }: { failure: ApiError | null }) {
  const t = useTranslations("connection");
  const [open, setOpen] = useState(false);
  const detailsId = useId();

  return (
    <div role="status" className={styles.indicator}>
      <p className={styles.line}>
        <span>{t("reconnecting")}</span>
        {failure && (
          <button
            type="button"
            className={controls.quiet}
            aria-expanded={open}
            aria-controls={detailsId}
            onClick={() => {
              setOpen(!open);
            }}
          >
            {t("details")}
          </button>
        )}
      </p>
      {failure && open && (
        <div id={detailsId}>
          {/* Keyed by the trace id, so "Copied" never labels a newer one. */}
          <ErrorDetails key={failure.traceId} error={failure} />
        </div>
      )}
    </div>
  );
}
