import { useQueryClient } from "@tanstack/react-query";
import type { InfiniteData } from "@tanstack/react-query";
import { useNavigate } from "react-router";
import { ApiError, apiClient } from "../api/client";
import type { KnokDto, KnoksResponse, UpdateKnokRequest } from "../api/types";
import { useAdmin } from "../contexts/AdminContext";

type CachedKnoks = InfiniteData<KnoksResponse> | KnoksResponse;

/** Janitor actions for one knok. Results are written straight into every cached list. */
export function useKnokAdmin(knok: KnokDto) {
  const { apiKey, logout } = useAdmin();
  const queryClient = useQueryClient();
  const navigate = useNavigate();

  // Swap the knok in cached lists, or drop it when `next` is null
  const patchCache = (next: KnokDto | null) => {
    const patchPage = (page: KnoksResponse): KnoksResponse => ({
      ...page,
      knoks: page.knoks.flatMap((k) =>
        k.id !== knok.id ? [k] : next ? [next] : []
      ),
    });
    queryClient.setQueriesData<CachedKnoks>({ queryKey: ["knoks"] }, (data) => {
      if (!data) return data;
      return "pages" in data
        ? { ...data, pages: data.pages.map(patchPage) }
        : patchPage(data);
    });
  };

  const run = async <T,>(action: (key: string) => Promise<T>): Promise<T> => {
    try {
      return await action(apiKey ?? "");
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) {
        logout();
        navigate("/janitor");
      }
      throw error; // Callers show the message
    }
  };

  return {
    update: async (changes: UpdateKnokRequest) =>
      patchCache(await run((key) => apiClient.updateKnok(knok.id, changes, key))),
    refresh: async (url: string | undefined) =>
      patchCache(await run((key) => apiClient.refreshKnok(knok.id, url, key))),
    remove: async () => {
      await run((key) => apiClient.deleteKnok(knok.id, key));
      patchCache(null);
    },
  };
}
