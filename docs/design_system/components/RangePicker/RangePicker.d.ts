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
