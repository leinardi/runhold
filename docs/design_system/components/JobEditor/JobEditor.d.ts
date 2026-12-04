/** JobEditor — new / edit maintenance job — type cards, name, scope, schedule (cadence + time, cron preview) and the prune policy with inline `.fmsg` validation. */
export interface JobEditorProps {
  mode?: any;
  category?: any;
  job?: any;
  onClose?: any;
  onCreate?: any;
  onSave?: any;
}
export declare function JobEditor(props: JobEditorProps): JSX.Element | null;
