/** ProgressBtn — inline action progress (states.md): [Run now] → [Running…] → [Done ✓]. */
export interface ProgressBtnProps {
  icon?: any;
  label?: any;
  runningLabel?: any; // default "Running…"
  doneLabel?: any; // default "Done"
  state?: any; // default "idle"
  onClick?: any;
  primary?: any; // default true
  sm?: any;
  disabled?: any;
  reason?: any;
}
export declare function ProgressBtn(props: ProgressBtnProps): JSX.Element | null;
