import { language } from './i18n';

const relativeDay = new Intl.RelativeTimeFormat(language, { numeric: 'auto' });
const fullDay = new Intl.DateTimeFormat(language, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
const moment = new Intl.DateTimeFormat(language, { dateStyle: 'long', timeStyle: 'short' });
const startOfDay = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate());

/** "Today", "Yesterday" or the full date, in the time zone of the device. */
export function dayLabel(time: string): string {
  const day = startOfDay(new Date(time));
  // Rounded, because days are 23 or 25 hours long when the clocks change.
  const age = Math.round((startOfDay(new Date()).getTime() - day.getTime()) / 86_400_000);
  const label = age === 0 || age === 1 ? relativeDay.format(-age, 'day') : fullDay.format(day);
  return label.charAt(0).toUpperCase() + label.slice(1);
}

export const dateAndTime = (time: string) => moment.format(new Date(time));
