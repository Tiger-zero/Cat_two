import { useCallback } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { replaceFiltersByFactor, stringifyFilters, useMemoFilterContext } from "@/contexts/MemoFilterContext";

export const useDateFilterNavigation = (destination?: string) => {
  const navigate = useNavigate();
  const location = useLocation();
  const { filters, setFilters } = useMemoFilterContext();

  const navigateToDateFilter = useCallback(
    (date: string) => {
      const selectedDate = filters.find((filter) => filter.factor === "displayTime")?.value;
      const clearDate = !destination && selectedDate === date;
      const nextFilters = replaceFiltersByFactor(filters, "displayTime", clearDate ? [] : [{ factor: "displayTime", value: date }]);
      const nextSearchParams = new URLSearchParams(destination ? undefined : location.search);
      if (nextFilters.length) nextSearchParams.set("filter", stringifyFilters(nextFilters));
      else nextSearchParams.delete("filter");
      if (!destination) setFilters(nextFilters);
      navigate({ pathname: destination ?? location.pathname, search: nextSearchParams.toString() });
    },
    [destination, filters, location.pathname, location.search, navigate, setFilters],
  );

  return navigateToDateFilter;
};
