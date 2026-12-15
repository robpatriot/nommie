import { useEffect, useState } from "react";
import { useServices } from "../app/services";

const MINUTE_MS = 60_000;

/**
 * The app's clock's time, read again each minute, so that what is worked
 * out from it is right again within a minute of changing.
 */
export function useNow(): number {
  const { clock } = useServices();
  const [now, setNow] = useState(() => clock.now());
  useEffect(() => {
    const tick = () => {
      setNow(clock.now());
      cancel = clock.setTimeout(tick, MINUTE_MS);
    };
    let cancel = clock.setTimeout(tick, MINUTE_MS);
    return () => {
      cancel();
    };
  }, [clock]);
  return now;
}
