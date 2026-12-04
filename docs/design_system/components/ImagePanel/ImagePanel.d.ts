/** ImagePanel — image & update panel on Workload Detail — declared / running / remote digests, the update outcome with its reason, release awareness, and Refresh digest when it applies. */
export interface ImagePanelProps {
  w?: any;
  onRefresh?: any;
  blocked?: any;
  inFlight?: any;
}
export declare function ImagePanel(props: ImagePanelProps): JSX.Element | null;
