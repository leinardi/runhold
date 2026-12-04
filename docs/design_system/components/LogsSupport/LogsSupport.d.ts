/** LogsSupport — logging driver / API-read support. */
export interface LogsSupportProps {
  driver?: any;
  available?: any;
  onOpenLogs?: any;
  blocked?: any;
}
export declare function LogsSupport(props: LogsSupportProps): JSX.Element | null;
