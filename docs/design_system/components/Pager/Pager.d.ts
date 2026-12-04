/** Pager — pagination footer — table variant (review 4.1): range label + prev/next. */
export interface PagerProps {
  page?: any;
  pageSize?: any;
  total?: any;
  onPage?: any;
  loading?: any;
  /** Stream mode (Activity log): "1–N of M" + load-more, or the end-of-log marker. */
  stream?: boolean;
  /** Stream: rows shown. */
  shown?: number;
  /** Stream: shown once everything is loaded. */
  endLabel?: string | null;
  /** Stream: load-more label. @default "Load older" */
  moreLabel?: string;
  onMore?: () => void;
}
export declare function Pager(props: PagerProps): JSX.Element | null;
