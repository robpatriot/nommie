import type { ReactNode } from "react";
import { useFormatter, useTranslations } from "use-intl";
import { LOCALES } from "../i18n/locale";
import { useAiName } from "../table/AiLabel";
import {
  AiPanel,
  HandSizes,
  NextGame,
  Pills,
  Scores,
  Seats,
  TrumpTrick,
} from "./GuidePictures";
import { useAiPlayers } from "./useAiPlayers";
import styles from "./GuidePage.module.css";

/** The tags the guide's messages may hold, and what each becomes. */
const TAGS = {
  b: (chunks: ReactNode) => <strong>{chunks}</strong>,
  red: (chunks: ReactNode) => <span className={styles.red}>{chunks}</span>,
  black: (chunks: ReactNode) => <span className={styles.black}>{chunks}</span>,
  k: (chunks: ReactNode) => <kbd className={styles.kbd}>{chunks}</kbd>,
};

const KEYS = ["move", "press", "bid", "close", "skip"] as const;

/**
 * The names the app's own controls and panels show, taken from their
 * messages so that the guide always calls each what the screen does.
 */
function useLabels() {
  const t = useTranslations();
  const format = useFormatter();
  return {
    lobby: {
      create: t("lobby.create"),
      join: t("lobby.actions.join"),
      watch: t("lobby.actions.watch"),
      mine: t("lobby.lists.mine.title"),
    },
    copy: t("setup.actions.copy"),
    rename: t("setup.actions.rename"),
    ready: t("setup.ready.mark"),
    start: t("setup.start.button"),
    addAi: t("setup.ai.add"),
    play: t("table.play.button"),
    confirmTrumps: t("table.panel.trump.confirm"),
    lastTrick: t("table.lastTrick.title"),
    history: t("table.history.button"),
    nextGame: {
      long: t("header.nextGame.long"),
      short: t("header.nextGame.short"),
    },
    seatBack: t("room.seatBack.button"),
    allFinished: t("lobby.lists.finished.all"),
    settings: t("header.settings"),
    themes: {
      standard: t("settings.theme.standard.label"),
      highRoller: t("settings.theme.high_roller.label"),
      oldtime: t("settings.theme.oldtime.label"),
    },
    languages: format.list(
      LOCALES.map((locale) => t(`settings.language.own.${locale}`)),
      { type: "conjunction" },
    ),
  };
}

const SECTIONS = ["rules", "start", "table", "between", "settings"] as const;

/**
 * The player guide, at `/guide`: the rules, then the app in the order a
 * player meets it, from the lobby to the settings.
 */
export function GuidePage() {
  const t = useTranslations("guide");

  return (
    <main className={styles.page}>
      <header className={styles.hero}>
        <h1 className={styles.title}>{t("title")}</h1>
        <p className={styles.lead}>{t("description")}</p>
      </header>
      <nav className={styles.toc} aria-labelledby="guide-toc">
        <h2 id="guide-toc" className={styles.tocTitle}>
          {t("toc.title")}
        </h2>
        <ol className={styles.chips}>
          {SECTIONS.map((section) => (
            <li key={section}>
              <a href={`#${section}`} className={styles.chip}>
                {t(`toc.${section}`)}
              </a>
            </li>
          ))}
        </ol>
      </nav>
      <Rules />
      <Start />
      <AtTheTable />
      <ComingAndGoing />
      <Settings />
    </main>
  );
}

function Section({
  id,
  kicker,
  title,
  description,
  children,
}: {
  id: string;
  kicker: string;
  title: string;
  description: ReactNode;
  children: ReactNode;
}) {
  return (
    <section id={id} className={styles.section} aria-labelledby={`${id}-title`}>
      <header className={styles.heading}>
        <p className={styles.kicker}>{kicker}</p>
        <h2 id={`${id}-title`} className={styles.sectionTitle}>
          {title}
        </h2>
        <p className={styles.text}>{description}</p>
      </header>
      {children}
    </section>
  );
}

/** One topic: its title, its words, and a picture below them if any. */
function Topic({
  title,
  children,
  picture,
}: {
  title: string;
  children: ReactNode;
  picture?: ReactNode;
}) {
  return (
    <div className={styles.topic}>
      <h3 className={styles.topicTitle}>{title}</h3>
      {children}
      {picture}
    </div>
  );
}

function Rules() {
  const t = useTranslations("guide.rules");
  const nutshell = useTranslations("guide.nutshell");

  return (
    <Section
      id="rules"
      kicker={t("kicker")}
      title={t("title")}
      description={t("description")}
    >
      <aside className={styles.nutshell} aria-labelledby="guide-nutshell">
        <h3 id="guide-nutshell" className={styles.nutshellTitle}>
          {nutshell("title")}
        </h3>
        <ul className={styles.nutshellList}>
          <li>{nutshell("players")}</li>
          <li>{nutshell("rounds")}</li>
          <li>{nutshell("bid")}</li>
          <li>{nutshell("bonus")}</li>
        </ul>
      </aside>
      <Topic title={t("players.title")}>
        <p className={styles.text}>{t("players.description")}</p>
      </Topic>
      <Topic title={t("rounds.title")} picture={<HandSizes />}>
        <p className={styles.text}>{t("rounds.description")}</p>
      </Topic>
      <Topic title={t("cards.title")}>
        <p className={styles.text}>{t("cards.description")}</p>
      </Topic>
      <Topic title={t("bidding.title")}>
        <p className={styles.text}>{t("bidding.description")}</p>
        <p className={styles.text}>{t("bidding.dealer")}</p>
        <p className={styles.example}>{t("bidding.example")}</p>
      </Topic>
      <Topic title={t("trumpSelection.title")}>
        <p className={styles.text}>
          {t.rich("trumpSelection.description", TAGS)}
        </p>
      </Topic>
      <Topic title={t("trickPlay.title")} picture={<TrumpTrick />}>
        <p className={styles.text}>{t("trickPlay.description")}</p>
        <p className={styles.example}>{t("trickPlay.example")}</p>
      </Topic>
      <Topic title={t("scoring.title")}>
        <p className={styles.text}>{t("scoring.description")}</p>
        <div className={styles.example}>
          <p>{t("scoring.examples")}</p>
          <ul className={styles.list}>
            <li>{t("scoring.made")}</li>
            <li>{t("scoring.missed")}</li>
            <li>{t("scoring.zero")}</li>
          </ul>
        </div>
      </Topic>
    </Section>
  );
}

function Start() {
  const labels = useLabels();
  const format = useFormatter();
  const t = useTranslations("guide.start");
  const offers = useAiPlayers();
  const aiName = useAiName();

  return (
    <Section
      id="start"
      kicker={t("kicker")}
      title={t("title")}
      description={t("description")}
    >
      <Topic title={t("lobby.title")}>
        <p className={styles.text}>
          {t.rich("lobby.description", { ...TAGS, ...labels.lobby })}
        </p>
      </Topic>
      <Topic title={t("invite.title")}>
        <p className={styles.text}>
          {t.rich("invite.description", { ...TAGS, copy: labels.copy })}
        </p>
      </Topic>
      <Topic title={t("startingGame.title")}>
        <p className={styles.text}>
          {t.rich("startingGame.description", {
            ...TAGS,
            ready: labels.ready,
            start: labels.start,
          })}
        </p>
        <p className={styles.text}>
          {t.rich("startingGame.rename", { ...TAGS, rename: labels.rename })}
        </p>
      </Topic>
      <Topic
        title={t("aiPlayers.title")}
        picture={
          offers !== null && offers.length > 0 && <AiPanel offers={offers} />
        }
      >
        <p className={styles.text}>{t("aiPlayers.description")}</p>
        <ul className={styles.list}>
          <li>{t.rich("aiPlayers.add", { ...TAGS, add: labels.addAi })}</li>
          <li>{t("aiPlayers.remove")}</li>
          <li>{t("aiPlayers.changeType")}</li>
        </ul>
        {offers !== null && offers.length > 0 && (
          <p className={styles.text}>
            {t("aiPlayers.available", {
              names: format.list(
                offers.map((offer) => aiName(offer.personality, offer.name)),
                { type: "conjunction" },
              ),
            })}
          </p>
        )}
      </Topic>
    </Section>
  );
}

function AtTheTable() {
  const labels = useLabels();
  const t = useTranslations("guide.table");
  const table = useTranslations("table");

  return (
    <Section
      id="table"
      kicker={t("kicker")}
      title={t("title")}
      description={t("description")}
    >
      <Topic title={t("playerHand.title")}>
        <p className={styles.text}>
          {t.rich("playerHand.description", { ...TAGS, play: labels.play })}
        </p>
      </Topic>
      <Topic title={t("seatCards.title")} picture={<Seats />}>
        <p className={styles.text}>
          {t.rich("seatCards.description", {
            ...TAGS,
            dealer: table("dealerShort"),
          })}
        </p>
      </Topic>
      <Topic title={t("trickArea.title")}>
        <p className={styles.text}>
          {t.rich("trickArea.description", {
            ...TAGS,
            lastTrick: labels.lastTrick,
          })}
        </p>
      </Topic>
      <Topic title={t("gameInfo.title")} picture={<Pills />}>
        <p className={styles.text}>{t("gameInfo.description")}</p>
      </Topic>
      <Topic title={t("biddingPanel.title")}>
        <p className={styles.text}>{t("biddingPanel.description")}</p>
      </Topic>
      <Topic title={t("scoreSidebar.title")} picture={<Scores />}>
        <p className={styles.text}>
          {t.rich("scoreSidebar.description", {
            ...TAGS,
            history: labels.history,
          })}
        </p>
      </Topic>
      <Topic title={t("keyboard.title")}>
        <p className={styles.text}>{t.rich("keyboard.description", TAGS)}</p>
        <dl className={styles.keys}>
          {KEYS.map((key) => (
            <div key={key} className={styles.keyRow}>
              <dt className={styles.keyNames}>
                {t.rich(`keyboard.${key}.keys`, TAGS)}
              </dt>
              <dd className={styles.keyText}>
                {t.rich(`keyboard.${key}.description`, {
                  ...TAGS,
                  confirm: labels.confirmTrumps,
                })}
              </dd>
            </div>
          ))}
        </dl>
      </Topic>
    </Section>
  );
}

function ComingAndGoing() {
  const labels = useLabels();
  const t = useTranslations("guide.between");

  return (
    <Section
      id="between"
      kicker={t("kicker")}
      title={t("title")}
      description={t("description")}
    >
      <Topic title={t("nextGameButton.title")} picture={<NextGame />}>
        <p className={styles.text}>
          {t.rich("nextGameButton.description", {
            ...TAGS,
            ...labels.nextGame,
          })}
        </p>
      </Topic>
      <Topic title={t("leavingGame.title")}>
        <p className={styles.text}>{t("leavingGame.description")}</p>
        <ul className={styles.list}>
          <li>{t("leavingGame.inLobby")}</li>
          <li>
            {t.rich("leavingGame.activeGame", {
              ...TAGS,
              seatBack: labels.seatBack,
            })}
          </li>
          <li>{t("leavingGame.last")}</li>
          <li>{t("leavingGame.spectator")}</li>
        </ul>
      </Topic>
      <Topic title={t("spectators.title")}>
        <p className={styles.text}>{t("spectators.description")}</p>
      </Topic>
      <Topic title={t("gameOver.title")}>
        <p className={styles.text}>
          {t.rich("gameOver.description", { ...TAGS, all: labels.allFinished })}
        </p>
      </Topic>
    </Section>
  );
}

function Settings() {
  const labels = useLabels();
  const t = useTranslations("guide.settings");

  return (
    <Section
      id="settings"
      kicker={t("kicker")}
      title={t("title")}
      description={t.rich("description", {
        ...TAGS,
        settings: labels.settings,
      })}
    >
      <ul className={styles.list}>
        <li>{t("name")}</li>
        <li>{t("look", labels.themes)}</li>
        <li>{t("language", { languages: labels.languages })}</li>
        <li>{t("confirm")}</li>
        <li>{t("pauses")}</li>
      </ul>
    </Section>
  );
}
