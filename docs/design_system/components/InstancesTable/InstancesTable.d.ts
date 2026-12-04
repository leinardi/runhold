/** InstancesTable — workload instances — ≤6 columns; a row opens Container Detail, or task inspect for a Swarm task that never got a container (`task` tag). */
export interface InstancesTableProps {
  instances?: any;
  onOpen?: any;
}
export declare function InstancesTable(props: InstancesTableProps): JSX.Element | null;
