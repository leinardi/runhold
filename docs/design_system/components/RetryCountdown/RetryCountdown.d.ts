/** RetryCountdown — reconnect countdown — honest about backoff (review §7.6): "retry in 4s · attempt 3", mono/tabular. */
export interface RetryCountdownProps {
  initial?: any; // default 4
  attempt?: any; // default 3
}
export declare function RetryCountdown(props: RetryCountdownProps): JSX.Element | null;
