import { timestampDate } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { useLocale, useTranslations } from "use-intl";
import { useServices } from "../app/services";
import { DeployStarter, type DeployReport } from "../gen/nommie/v1/admin_pb";
import page from "../history/HistoryPage.module.css";
import styles from "./DeploysPage.module.css";

/**
 * The report the environment's last deploy wrote as it ended: a headline
 * saying how it went, then the lines of the deployer's status as the host
 * printed them, untranslated. It is of that deploy, not of now: a poller
 * stopped since, or a value set, shows only after the next. A hold by the
 * poller is the exception: it stands above the rest while it lasts, its
 * reason untranslated too. Fetched each time the page opens, and asked
 * again after a failure until answered.
 */
export function DeploysPage() {
  const t = useTranslations();
  const { api, retried } = useServices();
  // undefined until answered; null when no deploy has written a report.
  const [report, setReport] = useState<DeployReport | null | undefined>();

  useEffect(() => {
    const controller = new AbortController();
    void retried(
      (signal) => api.admin.getDeployReport({}, { signal }),
      controller.signal,
    ).then((answer) => {
      if (!answer || controller.signal.aborted) return;
      setReport(answer.report ?? null);
    });
    return () => {
      controller.abort();
    };
  }, [api, retried]);

  if (report === undefined) {
    return <p className={page.message}>{t("loading")}</p>;
  }
  if (report === null) {
    return <p className={page.empty}>{t("admin.deploys.none")}</p>;
  }
  return <Report report={report} />;
}

function Report({ report }: { report: DeployReport }) {
  const t = useTranslations("admin.deploys");
  const locale = useLocale();
  const finished = report.finishedAt && timestampDate(report.finishedAt);
  const what =
    report.version === "none" || report.version === "unknown"
      ? report.tag
      : report.version;

  const held = report.hold?.heldAt && timestampDate(report.hold.heldAt);
  const written = (at: Date) =>
    new Intl.DateTimeFormat(locale, {
      dateStyle: "medium",
      timeStyle: "short",
    }).format(at);

  return (
    <section className={styles.report}>
      {report.hold && held && (
        <div className={styles.hold}>
          <p className={styles.headline}>
            {t("held", { version: report.hold.version })}
          </p>
          <p className={styles.facts}>
            {t.rich("heldSince", {
              date: written(held),
              time: (chunks) => (
                <time dateTime={held.toISOString()}>{chunks}</time>
              ),
            })}
          </p>
          <p className={styles.reason}>{report.hold.reason}</p>
        </div>
      )}
      <p className={styles.headline}>
        {report.exitCode === 0
          ? t("succeeded", { what })
          : t("failed", { what, code: report.exitCode })}
      </p>
      <p className={styles.facts}>
        {report.startedBy === DeployStarter.AUTOMATIC
          ? t("automatic")
          : t("manual")}
        {finished && (
          <>
            {" "}
            {/* A tag places the element: t.rich types a plain argument as text. */}
            {t.rich("finished", {
              date: written(finished),
              time: (chunks) => (
                <time dateTime={finished.toISOString()}>{chunks}</time>
              ),
            })}
          </>
        )}
      </p>
      <p className={styles.note}>{t("note")}</p>
      <dl className={styles.lines}>
        {report.status.map((line, index) => (
          <div key={index} className={styles.line}>
            <dt>{line.name}</dt>
            <dd>{line.value}</dd>
          </div>
        ))}
      </dl>
    </section>
  );
}
