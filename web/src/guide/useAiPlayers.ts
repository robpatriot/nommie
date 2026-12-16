import { useEffect, useState } from "react";
import { useServices } from "../app/services";
import type { AiOffer } from "../gen/nommie/v1/game_pb";

/**
 * The AI players a host may choose, fetched once when the component mounts.
 * Null until they arrive, and for good if the call fails: whoever shows
 * them leaves them out, and nothing else depends on them.
 */
export function useAiPlayers(): readonly AiOffer[] | null {
  const { api } = useServices();
  const [offers, setOffers] = useState<readonly AiOffer[] | null>(null);

  useEffect(() => {
    const abort = new AbortController();
    api.game
      .listAIPlayers({}, { signal: abort.signal })
      .then((response) => {
        setOffers(response.offeredAi);
      })
      .catch(() => {
        // Left out, as said above; a signed-out answer is handled by the
        // client itself.
      });
    return () => {
      abort.abort();
    };
  }, [api]);

  return offers;
}
