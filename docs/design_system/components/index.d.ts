/* Runhold Design System — component props (documentation, not type-checked).
   Every component is on window.RunholdDesignSystem_2aa18d. Sources: components/src/*.jsx.
   Generated from components/<Comp>/<Comp>.d.ts, in bundle order: edit those files. */
import * as React from "react";

/** Icon — renders a Lucide glyph as inline SVG at stroke 1.75, inheriting `currentColor`. */
export interface IconProps {
  name?: any;
  size?: any; // default 16
  stroke?: any; // default 1.75
  className?: any;
  style?: any;
}
export declare function Icon(props: IconProps): JSX.Element | null;

/** Pill — dot + label pill in one of the status families (`ok`, `warn`, `danger`, `info`, `release`, `neutral`, `offline`). */
export interface PillProps {
  variant?: any; // default "neutral"
  children?: any;
  pulse?: any;
}
export declare function Pill(props: PillProps): JSX.Element | null;

/** StatusPill — compact status pill for glanceable contexts, mapped from a status key to its family and label. */
export interface StatusPillProps {
  status?: any;
  pulse?: any;
}
export declare function StatusPill(props: StatusPillProps): JSX.Element | null;

/** StatusBadge — headline runtime state of a workload, task or container — always icon + text, never colour alone. */
export interface StatusBadgeProps {
  status?: any;
  pulse?: any;
}
export declare function StatusBadge(props: StatusBadgeProps): JSX.Element | null;

/** UpdateBadge — image/update policy outcome, never a bare "update available"; its tooltip states what Runhold will or won't do. */
export interface UpdateBadgeProps {
  update?: any;
  from?: any;
  to?: any;
  stale?: any;
  compact?: any;
}
export declare function UpdateBadge(props: UpdateBadgeProps): JSX.Element | null;

/** ReleaseBadge — upstream has published a newer version tag — informational only, violet, shown beside the update badge. */
export interface ReleaseBadgeProps {
  release?: any;
}
export declare function ReleaseBadge(props: ReleaseBadgeProps): JSX.Element | null;

/** ReleasePill — release column answer for every release status; violet only when a newer version exists, neutral otherwise. */
export interface ReleasePillProps {
  release?: any;
}
export declare function ReleasePill(props: ReleasePillProps): JSX.Element | null;

/** TypeChip — workload / owner type chip — one label form per type, everywhere it appears (list, detail header, owner column). */
export interface TypeChipProps {
  lg?: any;
  children?: any;
}
export declare function TypeChip(props: TypeChipProps): JSX.Element | null;

/** AgentPill — node-agent connectivity pill: online, degraded or offline (offline is a hollow amber dot, not red). */
export interface AgentPillProps {
  status?: any;
  pulse?: any;
}
export declare function AgentPill(props: AgentPillProps): JSX.Element | null;

/** ConditionBadge — runtime condition badge — one badge vocabulary with the status family: same chip shape, same casing, readable labels (review 2.3, accessibility.md). */
export interface ConditionBadgeProps {
  kind?: any;
  /** Tooltip in place of the kind's own (adds the measured figure). */
  title?: string;
}
export declare function ConditionBadge(props: ConditionBadgeProps): JSX.Element | null;

/** OverflowMenu — overflow (⋯) menu — the canonical home for rare/destructive actions (workloads.md § Quick Actions). */
export interface OverflowMenuProps {
  items?: any;
  label?: any;
  size?: any; // default 15
  btnClass?: any; // default "iconact"
}
export declare function OverflowMenu(props: OverflowMenuProps): JSX.Element | null;

/** MenuChip — filter chip with a value menu — the canonical filter-bar control for single-select facets (activity log and other audit surfaces). */
export interface MenuChipProps {
  chipClass?: any;
  chipLabel?: any;
  srLabel?: any;
  menuLabel?: any;
  icon?: any;
  items?: any;
  value?: any;
  onChange?: any;
}
export declare function MenuChip(props: MenuChipProps): JSX.Element | null;

/** FilterChip — facet chip with a value menu; shows the facet name while unset and the chosen value once set. */
export interface FilterChipProps {
  label?: any;
  value?: any; // default "all"
  options?: any;
  onChange?: any;
  allLabel?: any;
}
export declare function FilterChip(props: FilterChipProps): JSX.Element | null;

/** SortChip — sort chip — presentation ORDER, not narrowing. */
export interface SortChipProps {
  label?: any; // default "Sort"
  value?: any;
  options?: any;
  onChange?: any;
}
export declare function SortChip(props: SortChipProps): JSX.Element | null;

/** QuickFilters — ---- Filter bar ---------------------------------------------------------- ONE bar shape for every list view, four control roles in a fixed order: 1. */
export interface QuickFiltersProps {
  label?: any; // default "Quick filter"
  value?: any;
  onChange?: any;
  options?: any;
}
export declare function QuickFilters(props: QuickFiltersProps): JSX.Element | null;

/** FilterBar — the one filter-bar shape for every list view: search, quick filter, facet chips, then sort and a shown/total count. */
export interface FilterBarProps {
  label?: any;
  children?: any;
  dirty?: any;
  onClear?: any;
  shown?: any;
  total?: any;
  unit?: any;
  sort?: any;
}
export declare function FilterBar(props: FilterBarProps): JSX.Element | null;

/** Stale — stale-data marker — controller has not heard from the agent in-window. */
export interface StaleProps {
  since?: any;
}
export declare function Stale(props: StaleProps): JSX.Element | null;

/** BlockedBtn — a disabled button that explains why, with the reason in a tooltip on hover and keyboard focus. */
export interface BlockedBtnProps {
  className?: any; // default "btn secondary"
  icon?: any;
  iconSize?: any; // default 15
  label?: any;
  ariaLabel?: any;
  reason?: any;
  tipEnd?: any;
}
export declare function BlockedBtn(props: BlockedBtnProps): JSX.Element | null;

/** Copyable — copy affordance — a real button in the tab order (review 3.5): announced label, copies the FULL value (never a truncated display string — §7.2), and confirms with a glyph swap + polite live region. */
export interface CopyableProps {
  text?: any;
  value?: any;
  what?: any;
}
export declare function Copyable(props: CopyableProps): JSX.Element | null;

/** RelTime — relative timestamp — "4m ago" displayed, absolute on hover + a machine datetime (review 4.5). */
export interface RelTimeProps {
  rel?: any;
  abs?: any;
  dateTime?: any;
  className?: any;
}
export declare function RelTime(props: RelTimeProps): JSX.Element | null;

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

/** SortTh — sortable column header (review 4.2) — aria-sort on the th, whole content is the toggle button. */
export interface SortThProps {
  label?: any;
  k?: any;
  sort?: any;
  onSort?: any;
  num?: any;
  width?: any;
}
export declare function SortTh(props: SortThProps): JSX.Element | null;

/** RetryCountdown — reconnect countdown — honest about backoff (review §7.6): "retry in 4s · attempt 3", mono/tabular. */
export interface RetryCountdownProps {
  initial?: any; // default 4
  attempt?: any; // default 3
}
export declare function RetryCountdown(props: RetryCountdownProps): JSX.Element | null;

/** Skeleton — initial-load skeleton — matches the final table layout (shimmer rows). */
export interface SkeletonProps {
  rows?: any; // default 6
}
export declare function Skeleton(props: SkeletonProps): JSX.Element | null;

/** Empty — empty state — invites the next action, never implies Runhold authors IaC. */
export interface EmptyProps {
  icon?: any; // default "inbox"
  title?: any;
  body?: any;
  cta?: any;
  onCta?: any;
  ctaIcon?: string; // glyph on the CTA button
  /** "warn" | "danger" tints the glyph tile. */
  tone?: 'warn' | 'danger';
  /** No card around it (inside a panel that is already a surface). */
  plain?: boolean;
  /** Follows the body: a probe list, a recovery form. */
  children?: React.ReactNode;
}
export declare function Empty(props: EmptyProps): JSX.Element | null;

/** SearchInput — shared filter-bar search input — one look for filtering every list view (Workloads / Containers / Resources / Nodes). */
export interface SearchInputProps {
  value?: any;
  onChange?: any;
  placeholder?: any;
  width?: any; // default 240
  disabled?: boolean;
  /** Trailing read-out, e.g. a match count. */
  meta?: React.ReactNode;
}
export declare function SearchInput(props: SearchInputProps): JSX.Element | null;

/**
 * Button — verb-first actions, the one definition of `.btn` markup (buttons.css). One primary per view.
 * Prop names match the BitGauge system's Button. Runhold additions: `iconSize` and the `back` variant.
 * `disabledReason` keeps the button focusable (aria-disabled) and shows the reason in a tooltip.
 * @startingPoint section="Actions" subtitle="Primary / secondary / ghost / danger, back link" viewport="700x160"
 */
export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  /** "back" is the small ghost link above a detail page (leading chevron-left). @default "secondary" */
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'danger-solid' | 'back';
  /** sm 28 · md 34 · lg 38 px. @default "md" ("sm" for back) */
  size?: 'sm' | 'md' | 'lg';
  /** Leading Lucide glyph name. */
  icon?: string;
  /** Trailing glyph, e.g. "chevron-right". */
  iconAfter?: string;
  /** Glyph size in px. @default sm 14 · md 15 · lg 16 (back 15) */
  iconSize?: number;
  /** Square icon-only button (requires aria-label). */
  iconOnly?: boolean;
  /** Full width. */
  block?: boolean;
  disabled?: boolean;
  /** When disabled, keep it focusable and show this reason in a tooltip (aria-describedby). */
  disabledReason?: string;
  /** Tooltip anchor. @default "center" */
  tipAlign?: 'center' | 'end';
  children?: React.ReactNode;
}
export declare function Button(props: ButtonProps): JSX.Element;

/** JumpButton — the small arrow at the end of a row that jumps to its audit entries or target (`.act-jump`). */
export interface JumpButtonProps {
  /** Accessible name, e.g. "View audit entries for this run of prune-weekly". */
  label: string;
  /** Tooltip. @default label */
  title?: string;
  /** @default "arrow-up-right" */
  icon?: string;
  onClick?: () => void;
}
export declare function JumpButton(props: JumpButtonProps): JSX.Element;

/** LinkButton — an inline text link that acts (`.dash-link`): "View all", "View audit entries". */
export interface LinkButtonProps {
  /** Trailing glyph. @default "chevron-right" */
  icon?: string;
  children?: React.ReactNode;
  onClick?: () => void;
  style?: React.CSSProperties;
}
export declare function LinkButton(props: LinkButtonProps): JSX.Element;

/** IconButton — square borderless top-bar / panel-header control (`.icon-btn`). Always name it with `label`. */
export interface IconButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  icon: string;
  /** Glyph size in px. @default 16 */
  size?: number;
  /** Class on the glyph, e.g. "spin" while refreshing. */
  iconClassName?: string;
  /** aria-label. */
  label?: string;
}
export declare function IconButton(props: IconButtonProps): JSX.Element;

/**
 * Card — surface-2, hairline border, radius-lg (`.card`, surfaces.css), with an optional header row.
 * Prop names match the BitGauge system's Card. Runhold additions: `meta` and `compact`.
 * The title renders as a span unless `headingLevel` is given. `style` / `className` are for placement only.
 * @startingPoint section="Layout" subtitle="Card with header, icon and a table" viewport="700x260"
 */
export interface CardProps {
  title?: React.ReactNode;
  /** Header glyph (fg-subtle). */
  icon?: string;
  /** Right-aligned header actions. */
  actions?: React.ReactNode;
  /** Right-aligned muted caption in the header ("3 workloads · 7 containers"). */
  meta?: React.ReactNode;
  /** Wrap children in the 16 px body padding (`.card-b`). @default true */
  padded?: boolean;
  /** Tighter vertical body padding (a timeline). @default false */
  compact?: boolean;
  /** Clip children to the radius. Turn off when a popup must escape. @default true */
  clip?: boolean;
  /** Element, e.g. "section". @default "div" */
  as?: string;
  /** Render the title as h1–h6 instead of a span. */
  headingLevel?: 1 | 2 | 3 | 4 | 5 | 6;
  label?: string;
  labelledBy?: string;
  titleId?: string;
  className?: string;
  style?: React.CSSProperties;
  children?: React.ReactNode;
}
export declare function Card(props: CardProps): JSX.Element;

/** CardNote — the muted info line under a settings table (`.card-b.scope`). */
export interface CardNoteProps {
  /** @default "info" */
  icon?: string;
  children?: React.ReactNode;
  /** Placement only (margin). */
  style?: React.CSSProperties;
}
export declare function CardNote(props: CardNoteProps): JSX.Element;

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

/** TableWrap — the horizontal-scroll container (`.tbl-wrap`) a wide table sits in; the console pins its actions column. */
export interface TableWrapProps {
  children?: React.ReactNode;
  style?: React.CSSProperties;
  className?: string;
}
export declare function TableWrap(props: TableWrapProps): JSX.Element;

/**
 * Table — the one definition of `.tbl` markup: condensed caps heads, mono numeric columns, row links, flip to cards.
 * Prop names match the BitGauge system's Table. Runhold additions: `wrap` / `wrapStyle` (the scroll container
 * that pins the actions column) and `after` (a row rendered under a row: an expansion, an error disclosure).
 * Sortable columns render Runhold's `.sortable` / `.th-sort` header (arrow glyphs).
 * @startingPoint section="Layout" subtitle="Data table with a sortable column and row links" viewport="900x260"
 */
export interface TableColumn<R = any> {
  key?: string | number;
  /** Header text; also the cell's data-label in the `flip` card list. */
  label?: string;
  /** Header content in place of `label` (no data-label on the cells); null for an empty header. */
  head?: React.ReactNode;
  /** Attributes for the <th>: className, style, aria-label. */
  headProps?: React.ThHTMLAttributes<HTMLTableCellElement>;
  /** Makes the header a sort button and sets aria-sort. */
  sort?: 'none' | 'ascending' | 'descending';
  /** Right-aligned tabular column. */
  num?: boolean;
  width?: number | string;
  /** Cell content. @default row[key] */
  render?: (row: R, index: number) => React.ReactNode;
  /** Attributes for the cell: className, style, data-label, onClick. */
  cellProps?: (row: R, index: number) => React.TdHTMLAttributes<HTMLTableCellElement>;
  /** The cell is a <th scope="row">. */
  rowHeader?: boolean;
}
export interface TableGroup<R = any> {
  key?: string | number;
  label: React.ReactNode;
  headProps?: React.ThHTMLAttributes<HTMLTableCellElement>;
  rows: R[];
}
export interface TableProps<R = any> {
  columns: TableColumn<R>[];
  rows?: R[];
  groups?: TableGroup<R>[];
  /** Row ids (row.id or index) shown with the selected tint. */
  selected?: Array<string | number>;
  onRowClick?: (row: R) => void;
  /** A sortable header was pressed. */
  onSort?: (column: TableColumn<R>) => void;
  /** Attributes for each <tr> (className, role, tabIndex, handlers); `key` sets the React key. */
  rowProps?: (row: R, index: number) => React.HTMLAttributes<HTMLTableRowElement> & { key?: React.Key };
  /** A row rendered after each row (return null for none). */
  after?: (row: R, index: number) => React.ReactNode;
  label?: string;
  fixed?: boolean;
  /** Becomes a card list on phones. */
  flip?: boolean;
  /** Put the table in its horizontal-scroll `.tbl-wrap`. @default false */
  wrap?: boolean;
  wrapStyle?: React.CSSProperties;
  className?: string;
  style?: React.CSSProperties;
}
export declare function Table(props: TableProps): JSX.Element;

/**
 * Modal — a centred overlay on a scrim (`.modal-wrap` + `.scrim`) that is modal while `active`: the rest of the page is
 * inert, focus moves inside and Tab wraps; on close focus returns. Prop names match the BitGauge system's Modal; unlike
 * BitGauge's it carries the scrim. Give the content its role and label. ConfirmModal is the one alert dialog.
 */
export interface ModalProps {
  /** @default "div" */
  as?: string;
  /** @default true */
  active?: boolean;
  /** A click on the scrim. */
  onOutside?: (e: React.MouseEvent) => void;
  className?: string;
  children?: React.ReactNode;
  [attr: string]: unknown;
}
export declare function Modal(props: ModalProps): JSX.Element;

/** NodeChip — the node a resource runs on (`.nodechip`); a button that opens the node when `onClick` is given. */
export interface NodeChipProps {
  node: string;
  onClick?: () => void;
  /** Adds the agent-offline glyph (clickable chips only). */
  offline?: boolean;
}
export declare function NodeChip(props: NodeChipProps): JSX.Element;

/** NodeChips — a wrapped row of clickable node chips (`.nodechips`). */
export interface NodeChipsProps {
  nodes: string[];
  /** Node names whose agent is offline. */
  offline?: string[];
  onOpen?: (node: string) => void;
}
export declare function NodeChips(props: NodeChipsProps): JSX.Element;

/** SpecEmpty — the one-line "nothing here" inside a detail section (`.spec-empty`). */
export interface SpecEmptyProps {
  children?: React.ReactNode;
  style?: React.CSSProperties;
}
export declare function SpecEmpty(props: SpecEmptyProps): JSX.Element;

/** DetailActionBar — canonical action bar. */
export interface DetailActionBarProps {
  label?: any;
  children?: any;
}
export declare function DetailActionBar(props: DetailActionBarProps): JSX.Element | null;

/** ActionBtn — one action button. */
export interface ActionBtnProps {
  icon?: any;
  label?: any;
  onClick?: any;
  primary?: any;
  danger?: any;
  disabled?: any;
  reason?: any;
  tipSide?: any;
}
export declare function ActionBtn(props: ActionBtnProps): JSX.Element | null;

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

/** Section — titled section — same card vocabulary as the rest of the console. */
export interface SectionProps {
  icon?: any;
  title?: any;
  right?: any;
  children?: any;
  count?: any;
  pad?: any; // default true
  className?: any;
}
export declare function Section(props: SectionProps): JSX.Element | null;

/** KV — spec grid — label : value. */
export interface KVProps {
  rows?: any;
}
export declare function KV(props: KVProps): JSX.Element | null;

/** CopyableId — copyable monospace identifier (container/service/task ID). */
export interface CopyableIdProps {
  value?: any;
  short?: any;
  onCopy?: any;
  what?: any;
}
export declare function CopyableId(props: CopyableIdProps): JSX.Element | null;

/** Signal — state-specific troubleshooting signal. */
export interface SignalProps {
  variant?: any; // default "info"
  icon?: any;
  title?: any;
  children?: any;
  action?: any;
}
export declare function Signal(props: SignalProps): JSX.Element | null;

/** PortsTable — compact spec table of published ports. */
export interface PortsTableProps {
  ports?: any;
}
export declare function PortsTable(props: PortsTableProps): JSX.Element | null;

/** NetworksTable — compact spec table of attached networks and addresses. */
export interface NetworksTableProps {
  networks?: any;
}
export declare function NetworksTable(props: NetworksTableProps): JSX.Element | null;

/** MountsTable — compact spec table of mounts with type, source, destination and RO/RW mode. */
export interface MountsTableProps {
  mounts?: any;
}
export declare function MountsTable(props: MountsTableProps): JSX.Element | null;

/** ChipList — chip list — environment-variable NAMES (values redacted) or label entries. */
export interface ChipListProps {
  items?: any;
  redacted?: any;
  empty?: any;
  kind?: any;
  /** Mono chip text (digests, ports, constraints). */
  mono?: boolean;
}
export declare function ChipList(props: ChipListProps): JSX.Element | null;

/** LogsSupport — logging driver / API-read support. */
export interface LogsSupportProps {
  driver?: any;
  available?: any;
  onOpenLogs?: any;
  blocked?: any;
}
export declare function LogsSupport(props: LogsSupportProps): JSX.Element | null;

/** SiblingList — sibling instances — other containers/tasks of the same parent workload. */
export interface SiblingListProps {
  siblings?: any;
  currentId?: any;
  onOpen?: any;
  onOpenTask?: any;
}
export declare function SiblingList(props: SiblingListProps): JSX.Element | null;

/** ConnLostBanner — controller unreachable: the danger strip under the top bar (role="alert"), with a retry countdown. */
export interface ConnLostBannerProps {}
export declare function ConnLostBanner(props: ConnLostBannerProps): JSX.Element;

/** AgentOfflineBanner — an agent is offline — the warn strip under the top bar (`role="alert"`), with a *View node* button. */
export interface AgentOfflineBannerProps {
  node?: any;
  onView?: any;
}
export declare function AgentOfflineBanner(props: AgentOfflineBannerProps): JSX.Element | null;

/** NodeOfflineBlock — node detail — the explicit read-only block shown while the node's agent is unreachable. */
export interface NodeOfflineBlockProps {
  lastSeen?: any;
}
export declare function NodeOfflineBlock(props: NodeOfflineBlockProps): JSX.Element | null;

/** RefreshHistoryTable — one row per digest-refresh attempt (manual or scheduled); outcome uses the RunOutcome vocabulary. */
export interface RefreshHistoryTableProps {
  rows?: any;
}
export declare function RefreshHistoryTable(props: RefreshHistoryTableProps): JSX.Element | null;

/** ImagePanel — image & update panel on Workload Detail — declared / running / remote digests, the update outcome with its reason, release awareness, and Refresh digest when it applies. */
export interface ImagePanelProps {
  w?: any;
  onRefresh?: any;
  blocked?: any;
  inFlight?: any;
}
export declare function ImagePanel(props: ImagePanelProps): JSX.Element | null;

/** InstancesTable — workload instances — ≤6 columns; a row opens Container Detail, or task inspect for a Swarm task that never got a container (`task` tag). */
export interface InstancesTableProps {
  instances?: any;
  onOpen?: any;
}
export declare function InstancesTable(props: InstancesTableProps): JSX.Element | null;

/** SecHead — section header: title + description on the left, optional action on the right. */
export interface SecHeadProps {
  title?: any;
  desc?: any;
  action?: any;
}
export declare function SecHead(props: SecHeadProps): JSX.Element | null;

/** SetRow — a single labelled control row (label + help on the left, control on the right). */
export interface SetRowProps {
  label?: any;
  help?: any;
  children?: any;
}
export declare function SetRow(props: SetRowProps): JSX.Element | null;

/** Seg — segmented control for a small set of exclusive options, each with an optional icon. */
export interface SegProps {
  options?: any;
  value?: any;
  onChange?: any;
  ariaLabel?: any;
  /** "sm": the dense panel-toolbar size. */
  size?: 'sm';
  style?: React.CSSProperties;
}
export declare function Seg(props: SegProps): JSX.Element | null;

/** Switch — on/off switch for a single setting. */
export interface SwitchProps {
  checked?: any;
  onChange?: any;
  label?: any;
}
export declare function Switch(props: SwitchProps): JSX.Element | null;

/** SetEmpty — in-panel empty state for a settings section, with an optional call to action. */
export interface SetEmptyProps {
  icon?: any;
  title?: any;
  body?: any;
  cta?: any;
}
export declare function SetEmpty(props: SetEmptyProps): JSX.Element | null;

/** SafeCell — three states, not two. */
export interface SafeCellProps {
  state?: 'safe' | 'in-use' | 'protected' | string;
}
export declare function SafeCell(props: SafeCellProps): JSX.Element | null;

/** ReclaimBadge — marks a resource a prune would reclaim (Resources › Volumes). */
export interface ReclaimBadgeProps {
  /** @default "candidate" */
  label?: string;
}
export declare function ReclaimBadge(props: ReclaimBadgeProps): JSX.Element;

/** Bool — yes / No cell for boolean table columns. */
export interface BoolProps {
  v?: any;
}
export declare function Bool(props: BoolProps): JSX.Element | null;

/** CheckBtn — per-image update re-check. */
export interface CheckBtnProps {
  state?: any;
  onClick?: any;
  title?: any;
}
export declare function CheckBtn(props: CheckBtnProps): JSX.Element | null;

/** ConfirmModal — the ONE alert dialog. */
export interface ConfirmModalProps {
  config?: any;
  onCancel?: any;
  onConfirm?: any;
}
export declare function ConfirmModal(props: ConfirmModalProps): JSX.Element | null;

/** Toasts — toast stack — a polite live region of confirmations with optional actions. */
export interface ToastsProps {
  toasts?: any;
  onDismiss?: any;
}
export declare function Toasts(props: ToastsProps): JSX.Element | null;

/** RunOutcome — outcome of a maintenance run or target: ok, warning, skipped, failed, would change. */
export interface RunOutcomeProps {
  outcome?: any;
  label?: any;
}
export declare function RunOutcome(props: RunOutcomeProps): JSX.Element | null;

/** TargetResults — per-target run results — Target · Node · Result · Detail, monospace. */
export interface TargetResultsProps {
  rows?: any;
  more?: any;
  wouldLabel?: any;
}
export declare function TargetResults(props: TargetResultsProps): JSX.Element | null;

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

/** DryRunSheet — dry run — the maintenance preflight. */
export interface DryRunSheetProps {
  job?: any;
  data?: any;
  onClose?: any;
  onRunNow?: any;
}
export declare function DryRunSheet(props: DryRunSheetProps): JSX.Element | null;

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

/** Calendar — month grid shared by the date and range pickers. */
export interface CalendarProps {
  month?: any;
  onMonthChange?: any;
  selected?: any;
  onSelect?: any;
  min?: any;
  max?: any;
  disabledDate?: any;
  firstDayOfWeek?: any; // default 0
  showWeekNumbers?: any; // default false
  locale?: any;
  today?: any; // default new Date()
  autoFocus?: any; // default false
  rangePreview?: any; // default null
}
export declare function Calendar(props: CalendarProps): JSX.Element | null;

/** DatePicker — date field with a popover calendar, display/value formats, min/max and validation states. */
export interface DatePickerProps {
  value?: any;
  defaultValue?: any;
  onChange?: any;
  displayFormat?: any; // default "MMM D, YYYY"
  valueFormat?: any; // default "YYYY-MM-DD"
  min?: any;
  max?: any;
  disabledDate?: any;
  firstDayOfWeek?: any; // default 0
  showWeekNumbers?: any; // default false
  locale?: any;
  clearable?: any; // default true
  placeholder?: any; // default "Select date…"
  state?: any;
  readOnly?: any; // default false
  disabled?: any; // default false
  presentation?: any; // default "popover"
  label?: any;
  hint?: any;
  calendarIcon?: any; // default true
  id?: any;
  name?: any;
  autoFocus?: any;
  onOpenChange?: any;
  align?: any; // default "start"
}
export declare function DatePicker(props: DatePickerProps): JSX.Element | null;

/** TimePicker — time field with a popover, presets (now, start/end of day), 12/24-hour formats and validation. */
export interface TimePickerProps {
  value?: any;
  defaultValue?: any;
  onChange?: any;
  format?: any; // default "24h"
  minuteStep?: any; // default 1
  secondStep?: any; // default 1
  showSeconds?: any; // default false
  min?: any;
  max?: any;
  disabledTime?: any;
  separator?: any; // default ":"
  padHours?: any; // default true
  clearable?: any; // default true
  placeholder?: any;
  state?: any;
  readOnly?: any; // default false
  disabled?: any; // default false
  label?: any;
  hint?: any;
  timezone?: any;
  presets?: any; // default ["now", "sod", "eod"]
  id?: any;
  name?: any;
  align?: any; // default "start"
  onOpenChange?: any;
}
export declare function TimePicker(props: TimePickerProps): JSX.Element | null;

/** RangePicker — time-window picker composed from the date and time pickers, with presets such as Last 15 minutes. */
export interface RangePickerProps {
  value?: any;
  defaultValue?: any;
  onChange?: any;
  mode?: any; // default "datetime"
  presets?: any; // default ["15m", "1h", "6h", "24h", "7d"]
  defaultPreset?: any;
  min?: any;
  max?: any;
  minDurationMs?: any;
  maxDurationMs?: any;
  firstDayOfWeek?: any; // default 0
  locale?: any;
  format12h?: any; // default false
  minuteStep?: any; // default 1
  showSeconds?: any; // default false
  clearable?: any; // default true
  autoApply?: any; // default false
  dynamicEnd?: any; // default false
  placeholder?: any; // default "Select range…"
  label?: any;
  hint?: any;
  timezone?: any;
  align?: any; // default "end"
  triggerClassName?: any;
  onOpenChange?: any;
}
export declare function RangePicker(props: RangePickerProps): JSX.Element | null;

/** CardActions — canonical quick-action set. */
export interface CardActionsProps {
  w?: any;
  onOpen?: any;
  onLogs?: any;
  onTerminal?: any;
  onInspect?: any;
  onRestart?: any;
  onRefresh?: any;
  onMore?: any;
  onForceRefresh?: any;
  onStop?: any;
  onCopy?: any;
}
export declare function CardActions(props: CardActionsProps): JSX.Element | null;

/** WorkloadCard — the primary workload unit: status and condition badges, image, update outcome, release, placement and quick actions, in a card that reflows in a grid. */
export interface WorkloadCardProps {
  w?: any;
  onOpenWorkload?: any;
  [handler: string]: any;
}
export declare function WorkloadCard(props: WorkloadCardProps): JSX.Element | null;

/** InventoryStrip — the Dashboard's orientation tiles; each one is a button into the list it counts. */
export interface InventoryItem { label: string; value: React.ReactNode; icon: string; hint: string; onClick?: () => void; }
export interface InventoryStripProps {
  items: InventoryItem[];
  /** @default "Inventory" */
  label?: string;
}
export declare function InventoryStrip(props: InventoryStripProps): JSX.Element;

/** DashSection — a titled Dashboard region (`.dash-section`) with an optional count and "View all" link. */
export interface DashSectionProps {
  icon: string;
  title: string;
  count?: number;
  /** @default "View all" */
  moreLabel?: string;
  onMore?: () => void;
  /** aria-label. @default title */
  label?: string;
  children?: React.ReactNode;
}
export declare function DashSection(props: DashSectionProps): JSX.Element;

/** ProblemRow — one actionable problem on the Dashboard; the whole row navigates to the affected resource. */
export interface ProblemRowProps {
  icon: string;
  sev: 'danger' | 'warn';
  title: React.ReactNode;
  detail: React.ReactNode;
  /** Short kind tag, e.g. "replica deficit". */
  tag: React.ReactNode;
  onClick?: () => void;
}
export declare function ProblemRow(props: ProblemRowProps): JSX.Element;

/** MaintOpportunity — an available maintenance action on the Dashboard (an opportunity, not a problem). */
export interface MaintOpportunityProps {
  icon: string;
  /** @default "neutral" */
  tone?: 'info' | 'neutral';
  title: React.ReactNode;
  detail: React.ReactNode;
  /** The row's Button. */
  actions?: React.ReactNode;
}
export declare function MaintOpportunity(props: MaintOpportunityProps): JSX.Element;

/** DisabledAction — an action that is unavailable, rendered as a disabled button with its reason. */
export interface DisabledActionProps {
  label?: any;
  icon?: any;
  reason?: any;
}
export declare function DisabledAction(props: DisabledActionProps): JSX.Element | null;

/** ContainerCard — containers view — instance-scoped escape hatch behind Workloads. */
export interface ContainerCardProps {
  c?: any;
  wl?: any;
  stale?: any;
  onOpenContainer?: any;
  onLogs?: any;
  onTerminal?: any;
  onRestart?: any;
}
export declare function ContainerCard(props: ContainerCardProps): JSX.Element | null;

/** NodeCard — node as a card: agent health, role, a disk-usage gauge with the reclaimable amount, and service/container counts. */
export interface NodeCardProps {
  n?: any;
  onOpenNode?: any;
  onInspect?: any;
}
export declare function NodeCard(props: NodeCardProps): JSX.Element | null;

/** ActivityRows — the audit/event rows shared by the Dashboard stream and the Activity log. */
export interface ActivityRowsProps {
  rows: Array<{ t: string; rel: string; actor: string; action: string; target: string; detail: string; result: string }>;
  /** Dashboard stream: no jump column. */
  compact?: boolean;
  onNav?: (view: string) => void;
  /** Resolves a row's target to { label, ... } for the jump button, or null when it has no detail route. */
  resolveTarget?: (row: any) => { label: string } | null;
  onOpenTarget?: (dest: any) => void;
}
export declare function ActivityRows(props: ActivityRowsProps): JSX.Element;

/**
 * Slot — fills a component's element prop from markup. On a Design canvas a component is written as
 * <x-import component-from-global-scope="RunholdDesignSystem_2aa18d.<Comp>">, whose attributes cannot hold an
 * element: put the element in a Slot child named after the prop instead
 * (<x-import component-from-global-scope="RunholdDesignSystem_2aa18d.Slot" name="actions">…</x-import>).
 * Every component in the bundle accepts Slot children; a prop given directly wins over a slot of the same name.
 * Slot itself renders nothing. In JSX, pass the element as the prop.
 */
export interface SlotProps {
  /** The prop to fill: "actions", "meta", "title", "body", "right", "sort"… */
  name: string;
  children?: React.ReactNode;
}
export declare function Slot(props: SlotProps): null;
/** Run once by the bundle after every component is registered; not for direct use. */
export declare function applySlots(ns: Record<string, unknown>): void;
