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
