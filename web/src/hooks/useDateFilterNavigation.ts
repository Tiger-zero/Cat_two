import { useCallback } from "react";
import { useNavigate } from "react-router-dom";
import { getFilterSearch, replaceFiltersByFactor, useMemoFilterContext } from "@/contexts/MemoFilterContext";

export const useDateFilterNavigation = (destination?: string) => {
  const navigate = useNavigate();
  const { filters, setFilters } = useMemoFilterContext();

  const navigateToDateFilter = useCallback(
    (date: string) => {
      const selectedDate = filters.find((filter) => filter.factor === "displayTime")?.value;
      const clearDate = !destination && selectedDate === date;
      const nextFilters = replaceFiltersByFactor(filters, "displayTime", clearDate ? [] : [{ factor: "displayTime", value: date }]);
      if (destination) navigate(destination + getFilterSearch(nextFilters));
      else setFilters(nextFilters);
    },
    [destination, filters, navigate, setFilters],
  );

  return navigateToDateFilter;
};
