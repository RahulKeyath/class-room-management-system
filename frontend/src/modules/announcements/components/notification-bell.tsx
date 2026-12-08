import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Bell, CheckCheck, Loader2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { Skeleton } from "@/components/ui/skeleton";
import { api, type NotificationItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import {
  badgeLabel,
  markAllUpTo,
  notificationKeys,
  sameInstitutionPlaceholder,
} from "../lib";
import { useNotificationActions, useUnreadCount } from "../use-notifications";
import { NotificationDetailSheet } from "./notification-detail-sheet";
import { NotificationRow } from "./notification-row";

const LATEST = 8;

/**
 * The header's bell: how many of the account's notifications are unread,
 * polled, and the latest of them on a click, newest first (a school's
 * standing pinned notices never crowd out what just arrived). Rendered only
 * for an account that receives notifications.
 */
export function NotificationBell() {
  const { user, permissions } = useAuth();
  const enabled = hasCapability(permissions, "viewNotifications");
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<NotificationItem | null>(null);

  const unread = useUnreadCount(enabled);
  const latest = useQuery({
    queryKey: notificationKeys.latest(user.institution_id),
    queryFn: () => api.getNotifications({ limit: LATEST, sort: "recent" }),
    enabled: enabled && open,
    staleTime: 15_000,
    placeholderData: sameInstitutionPlaceholder(user.institution_id),
  });
  const { markRead, markUnread, markAllRead } = useNotificationActions();

  if (!enabled) return null;

  const count = unread.data?.count ?? 0;
  const label = badgeLabel(count, unread.data?.capped ?? false);
  const items = latest.data?.items ?? [];
  const upTo = markAllUpTo(items, unread.data?.latest_unread_at);

  const openItem = (item: NotificationItem) => {
    if (!item.is_read) markRead.mutate(item.id);
    setOpen(false);
    // Read now, so it can be marked unread again from the sheet
    setSelected(item.is_read ? item : { ...item, is_read: true });
  };

  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="icon"
            className="relative h-9 w-9 text-muted-foreground hover:text-foreground"
            aria-label={
              label ? `Notifications, ${label} unread` : "Notifications"
            }
          >
            <Bell className="h-[18px] w-[18px]" />
            {label && (
              <span
                data-testid="bell-badge"
                className="absolute -right-0.5 -top-0.5 flex h-[18px] min-w-[18px] items-center justify-center rounded-full bg-rose-600 px-1 text-[10px] font-semibold leading-none text-white ring-2 ring-card tabular-nums"
              >
                {label}
              </span>
            )}
          </Button>
        </PopoverTrigger>
        <PopoverContent
          align="end"
          sideOffset={8}
          className="w-[min(22rem,calc(100vw-2rem))] p-0"
        >
          <div className="flex items-center justify-between gap-2 border-b px-4 py-3">
            <div>
              <p className="text-sm font-semibold">Notifications</p>
              <p className="text-xs text-muted-foreground">
                {count > 0 ? `${label} unread` : "You're all caught up"}
              </p>
            </div>
            <Button
              variant="ghost"
              size="sm"
              className="h-8 gap-1.5 text-xs"
              disabled={count === 0 || !upTo || markAllRead.isPending}
              onClick={() => markAllRead.mutate(upTo)}
            >
              {markAllRead.isPending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <CheckCheck className="h-3.5 w-3.5" />
              )}
              Mark all read
            </Button>
          </div>
          <div className="max-h-[min(26rem,70vh)] overflow-y-auto p-1.5">
            {latest.isPending ? (
              <div className="space-y-2 p-2">
                {[0, 1, 2].map((i) => (
                  <Skeleton key={i} className="h-14 w-full rounded-xl" />
                ))}
              </div>
            ) : latest.isError ? (
              <p className="px-3 py-6 text-center text-sm text-muted-foreground">
                Notifications could not be loaded.
              </p>
            ) : items.length === 0 ? (
              <p className="px-3 py-8 text-center text-sm text-muted-foreground">
                Nothing here yet. Announcements and alerts for you will appear
                here.
              </p>
            ) : (
              items.map((item) => (
                <NotificationRow
                  key={item.id}
                  item={item}
                  onOpen={openItem}
                  compact
                />
              ))
            )}
          </div>
          <div className="border-t p-1.5">
            <Button
              variant="ghost"
              size="sm"
              className="w-full"
              onClick={() => {
                setOpen(false);
                void navigate({ to: "/announcements" });
              }}
            >
              View all
            </Button>
          </div>
        </PopoverContent>
      </Popover>
      <NotificationDetailSheet
        item={selected}
        onOpenChange={(o) => !o && setSelected(null)}
        markingUnread={markUnread.isPending}
        onMarkUnread={(item) =>
          markUnread.mutate(item.id, { onSuccess: () => setSelected(null) })
        }
      />
    </>
  );
}
