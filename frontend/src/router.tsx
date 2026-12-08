import { MutationCache, QueryClient } from "@tanstack/react-query";
import { createRouter } from "@tanstack/react-router";
import { routeTree } from "./routeTree.gen";
import { DASHBOARD_SUMMARY_KEY } from "./modules/dashboard/lib";
import { NOTIFICATIONS_KEY } from "./modules/announcements/lib";

export const getRouter = () => {
  const queryClient: QueryClient = new QueryClient({
    // The dashboard summary spans every module, so any change made on another
    // page leaves it stale; it refetches the next time the dashboard shows.
    // So may the bell and feed: a broadcast, released results or an absence
    // marked anywhere can raise a notification.
    mutationCache: new MutationCache({
      onSuccess: () =>
        Promise.all([
          queryClient.invalidateQueries({ queryKey: DASHBOARD_SUMMARY_KEY }),
          queryClient.invalidateQueries({ queryKey: NOTIFICATIONS_KEY }),
        ]),
    }),
  });

  const router = createRouter({
    routeTree,
    context: { queryClient },
    scrollRestoration: true,
    defaultPreloadStaleTime: 0,
  });

  return router;
};
