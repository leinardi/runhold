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
