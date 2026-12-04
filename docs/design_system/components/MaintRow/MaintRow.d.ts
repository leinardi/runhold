/** MaintRow — maintenance job row — schedule (cron + words), enabled pill, offline-target marker, last outcome, next run, and the canonical quick actions (Run now with inline progress, Dry run). */
export interface MaintRowProps {
  m?: any;
  data?: any;
  runState?: any;
  onOpen?: any;
  onRun?: any;
  onDryRun?: any;
}
export declare function MaintRow(props: MaintRowProps): JSX.Element | null;
