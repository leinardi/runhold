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
