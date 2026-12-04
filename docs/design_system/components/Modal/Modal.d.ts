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
