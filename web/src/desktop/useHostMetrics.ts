import { useSnapshot } from "../lib/useSnapshot";
import { HostMetrics, readHostMetrics } from "./api";

export interface HostMetricsView {
  metrics?: HostMetrics;
  disconnected: boolean;
}

// Polls utilisation while the page is visible; the last successful reading is
// kept and marked stale when a poll fails.
export function useHostMetrics(): HostMetricsView {
  const { data, error } = useSnapshot(readHostMetrics, 1);
  return { metrics: data, disconnected: Boolean(error) };
}
