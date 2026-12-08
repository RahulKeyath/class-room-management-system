import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

import { api, apiErrorMessage } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { NOTIFICATIONS_KEY, notificationKeys } from "./lib";

/**
 * The bell's figure, polled once a minute while the tab is in view and on
 * focus. Keyed by institution, so a different tenant never reads another's.
 */
export function useUnreadCount(enabled = true) {
  const { user } = useAuth();
  return useQuery({
    queryKey: notificationKeys.unread(user.institution_id),
    queryFn: api.getUnreadNotificationCount,
    enabled,
    staleTime: 30_000,
    refetchInterval: 60_000,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
  });
}

/**
 * Reading one item, marking one unread again and marking everything read,
 * each refreshing the feed and bell. Nothing can be dismissed: what is
 * addressed to an account stays in its feed.
 */
export function useNotificationActions() {
  const client = useQueryClient();
  const refresh = () =>
    client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
  const failed = (what: string) => (err: unknown) =>
    toast.error(`Could not ${what}`, { description: apiErrorMessage(err) });

  const markRead = useMutation({
    mutationFn: (id: number) => api.markNotificationRead(id),
    onSuccess: refresh,
    // Opening an item still works; it just stays unread
    onError: () => {},
  });
  const markUnread = useMutation({
    mutationFn: (id: number) => api.markNotificationUnread(id),
    onSuccess: () => {
      toast.success("Marked as unread");
      return refresh();
    },
    onError: failed("mark it unread"),
  });
  const markAllRead = useMutation({
    mutationFn: (upTo?: string) => api.markAllNotificationsRead(upTo),
    onSuccess: refresh,
    onError: failed("mark everything read"),
  });
  return { markRead, markUnread, markAllRead };
}
