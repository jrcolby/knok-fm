import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { apiClient } from "../api/client";
import type { KnokDto } from "../api/types";

interface UseInfiniteKnoksOptions {
  searchQuery?: string;
  knockermixOnly?: boolean;
  enabled?: boolean;
}

interface UseInfiniteKnoksResult {
  knoks: KnokDto[];
  isLoading: boolean;
  isFetchingNextPage: boolean;
  hasNextPage: boolean;
  error: Error | null;
  fetchNextPage: () => void;
  refetch: () => void;
}

export function useInfiniteKnoks({
  searchQuery,
  knockermixOnly = false,
  enabled = true,
}: UseInfiniteKnoksOptions): UseInfiniteKnoksResult {
  const [isTyping, setIsTyping] = useState(false);

  const isSearchMode = !!searchQuery;

  // Infinite query for timeline knoks (global, all servers)
  const timelineQuery = useInfiniteQuery({
    queryKey: ["knoks", "timeline", { knockermixOnly }], // No serverId - global timeline
    queryFn: ({ pageParam }) => apiClient.getKnoks(pageParam, 25, knockermixOnly), // Global endpoint
    enabled: enabled && !isSearchMode,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => {
      // Return the cursor for the next page, or undefined if no more pages
      return lastPage.has_more ? lastPage.cursor : undefined;
    },
    staleTime: 0, // Always refetch on window focus
    refetchOnWindowFocus: true, // Refetch when coming back to the page
  });

  // Infinite query for search results (global, not server-specific)
  const searchQuery_infinite = useInfiniteQuery({
    queryKey: ["knoks", "search", searchQuery, { knockermixOnly }],
    queryFn: ({ pageParam }) =>
      apiClient.searchKnoks(searchQuery!, pageParam, knockermixOnly),
    enabled: false, // Manual control with debouncing
    // don't refetch on window focus for ephemeral manual searches
    refetchOnWindowFocus: false,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (lastPage) => {
      return lastPage.has_more ? lastPage.cursor : undefined;
    },
    staleTime: 1000 * 60 * 5, // Cache for 5 minutes
  });

  // Debounced search effect
  useEffect(() => {
    // Only depend on the input values, not the entire query object.
    // Including the full `searchQuery_infinite` result in deps can
    // change identity across renders and cause the debounce effect
    // to re-schedule repeatedly which leads to repeated refetches.
    if (!searchQuery || !enabled) {
      setIsTyping(false);
      return;
    }

    setIsTyping(true);

    const timeoutId = setTimeout(() => {
      // call the refetch function from the query result
      searchQuery_infinite.refetch();
      setTimeout(() => setIsTyping(false), 50);
    }, 300); // Debounce by 300ms

    return () => clearTimeout(timeoutId);
    // intentionally omit the query result object from deps
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searchQuery, enabled, knockermixOnly]);

  // Choose the appropriate query based on mode
  const activeQuery = isSearchMode ? searchQuery_infinite : timelineQuery;

  // Flatten all pages into a single array of knoks
  const knoks: KnokDto[] =
    activeQuery.data?.pages.flatMap((page) => page.knoks) ?? [];

  // Determine loading state
  const isLoading = isSearchMode
    ? searchQuery_infinite.isLoading || isTyping
    : timelineQuery.isLoading;

  return {
    knoks,
    isLoading,
    isFetchingNextPage: activeQuery.isFetchingNextPage,
    hasNextPage: activeQuery.hasNextPage ?? false,
    error: activeQuery.error,
    fetchNextPage: activeQuery.fetchNextPage,
    refetch: () => {
      if (isSearchMode) {
        searchQuery_infinite.refetch();
      } else {
        timelineQuery.refetch();
      }
    },
  };
}
