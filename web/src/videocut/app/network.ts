// useOffline: whether the network is down, for the film page (PRD A.2
// 网络中断, M6-1). The browser says it is offline, or the project's reads or
// the timeline's have failed at the network twice in a row (the user's
// decision of 12-04: both signals). While it is down the top bar says so
// once, and the preview does not say a shot failed.
import { hashKey, type QueryKey, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, useSyncExternalStore } from "react";

import { APIError } from "../../api/client";
import { keys } from "./works";

// IN_A_ROW is how many reads in a row must fail at the network: one alone
// may be a moment's gap (each read is already tried twice, VideoCutPanel).
const IN_A_ROW = 2;

const onOnlineChange = (changed: () => void) => {
  window.addEventListener("online", changed);
  window.addEventListener("offline", changed);
  return () => {
    window.removeEventListener("online", changed);
    window.removeEventListener("offline", changed);
  };
};

const atTheNetwork = (error: unknown) => error instanceof APIError && error.code === "network_error";

// failedInARow counts a query's reads that failed at the network since its
// last read that came back.
function useFailedInARow(key: QueryKey): number {
  const client = useQueryClient();
  const [count, setCount] = useState(0);
  const hash = hashKey(key);
  useEffect(
    () =>
      client.getQueryCache().subscribe((event) => {
        if (event.type !== "updated" || event.query.queryHash !== hash) return;
        if (event.action.type === "success") setCount(0);
        else if (event.action.type === "error") {
          const network = atTheNetwork(event.action.error);
          setCount((n) => (network ? n + 1 : 0));
        }
      }),
    [client, hash],
  );
  return count;
}

export function useOffline(workId: string): boolean {
  const online = useSyncExternalStore(onOnlineChange, () => navigator.onLine);
  const work = useFailedInARow(keys.work(workId));
  const timeline = useFailedInARow(keys.timeline(workId));
  return !online || work >= IN_A_ROW || timeline >= IN_A_ROW;
}
