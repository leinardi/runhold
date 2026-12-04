/** Signal — state-specific troubleshooting signal. */
export interface SignalProps {
  variant?: any; // default "info"
  icon?: any;
  title?: any;
  children?: any;
  action?: any;
}
export declare function Signal(props: SignalProps): JSX.Element | null;
