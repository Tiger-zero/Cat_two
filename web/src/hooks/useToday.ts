import { useEffect, useState } from "react";
import { getLocalDayTimestampRange, getToday } from "@/lib/calendar-utils";

export function useToday() {
  const [today, setToday] = useState(getToday);
  useEffect(() => {
    const refresh = () => setToday(getToday());
    const midnight = getLocalDayTimestampRange(today)!.endTimestamp * 1000;
    const timer = window.setTimeout(refresh, midnight - Date.now());
    window.addEventListener("focus", refresh);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("focus", refresh);
    };
  }, [today]);
  return today;
}
