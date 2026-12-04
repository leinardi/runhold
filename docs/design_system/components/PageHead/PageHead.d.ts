/**
 * PageHead — the title block at the top of every list screen (`.page-head`): h1, one-line subtitle, actions.
 * @startingPoint section="Layout" subtitle="Screen title with subtitle and a primary action" viewport="900x120"
 */
export interface PageHeadProps {
  title: React.ReactNode;
  sub?: React.ReactNode;
  /** Right-hand actions, usually one Button. */
  actions?: React.ReactNode;
}
export declare function PageHead(props: PageHeadProps): JSX.Element;
