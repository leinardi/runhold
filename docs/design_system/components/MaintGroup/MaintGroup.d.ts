/** MaintGroup — one job-category group on the Maintenance page — header with count, then a `<MaintRow>` per job, or an empty state that invites creating one. */
export interface MaintGroupProps {
  group?: any;
  jobs?: any;
  data?: any;
  runStates?: any; // default {}
  onOpenJob?: any;
  onRunJob?: any;
  onDryRun?: any;
  onNewJob?: any;
}
export declare function MaintGroup(props: MaintGroupProps): JSX.Element | null;
