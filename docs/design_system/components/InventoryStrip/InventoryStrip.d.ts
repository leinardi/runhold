/** InventoryStrip — the Dashboard's orientation tiles; each one is a button into the list it counts. */
export interface InventoryItem { label: string; value: React.ReactNode; icon: string; hint: string; onClick?: () => void; }
export interface InventoryStripProps {
  items: InventoryItem[];
  /** @default "Inventory" */
  label?: string;
}
export declare function InventoryStrip(props: InventoryStripProps): JSX.Element;
