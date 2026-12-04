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
