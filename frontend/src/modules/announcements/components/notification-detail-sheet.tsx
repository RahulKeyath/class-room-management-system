import { useNavigate } from "@tanstack/react-router";
import { ArrowRight, Mail, Pin } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { NotificationItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { canOpen } from "@/modules/dashboard/feature-catalog";
import {
  AUDIENCE_LABELS,
  CATEGORY_LABELS,
  KIND_LABELS,
  PRIORITY_CLASSES,
  PRIORITY_LABELS,
  RECIPIENT_LABELS,
  deepLink,
  localTime,
} from "../lib";

/**
 * One notification in full. Its title and body are the author's plain text:
 * rendered as text (line breaks kept), never as markup. Its deep link is
 * offered only when the account may open that page; once read, it can be
 * marked unread again.
 */
export function NotificationDetailSheet({
  item,
  onOpenChange,
  onMarkUnread,
  markingUnread,
}: {
  item: NotificationItem | null;
  onOpenChange: (open: boolean) => void;
  onMarkUnread?: (item: NotificationItem) => void;
  markingUnread?: boolean;
}) {
  const navigate = useNavigate();
  const { permissions } = useAuth();
  const link = item ? deepLink(item) : null;
  const canNavigate = link !== null && canOpen(permissions, link.to);
  const canMarkUnread = Boolean(onMarkUnread && item?.is_read);

  return (
    <Sheet open={item !== null} onOpenChange={onOpenChange}>
      <SheetContent className="w-full sm:max-w-lg overflow-y-auto">
        {item && (
          <>
            <SheetHeader className="space-y-3 text-left">
              <div className="flex flex-wrap items-center gap-1.5">
                {item.pinned && (
                  <Badge variant="outline" className="gap-1">
                    <Pin className="h-3 w-3" /> Pinned
                  </Badge>
                )}
                <Badge variant="secondary">{KIND_LABELS[item.kind]}</Badge>
                <Badge variant="outline">
                  {CATEGORY_LABELS[item.category]}
                </Badge>
                {item.priority !== "normal" && (
                  <Badge
                    variant="outline"
                    className={cn(PRIORITY_CLASSES[item.priority])}
                  >
                    {PRIORITY_LABELS[item.priority]}
                  </Badge>
                )}
              </div>
              <SheetTitle className="text-xl leading-snug break-words">
                {item.title}
              </SheetTitle>
              <SheetDescription>
                {item.author_name ? `${item.author_name} · ` : ""}
                {localTime(item.publish_at)}
              </SheetDescription>
            </SheetHeader>

            <div
              className="mt-6 whitespace-pre-wrap break-words text-sm leading-relaxed text-foreground"
              data-testid="notification-body"
            >
              {item.body}
            </div>

            <dl className="mt-6 space-y-1.5 rounded-xl border bg-muted/30 p-3 text-xs">
              <div className="flex justify-between gap-3">
                <dt className="text-muted-foreground">Published</dt>
                <dd>
                  <time dateTime={item.publish_at} className="tabular-nums">
                    {localTime(item.publish_at)}
                  </time>
                </dd>
              </div>
              <div className="flex justify-between gap-3">
                <dt className="text-muted-foreground">Sent to</dt>
                <dd className="text-right">
                  {AUDIENCE_LABELS[item.audience_type]} ·{" "}
                  {RECIPIENT_LABELS[item.recipient_group]}
                </dd>
              </div>
              {item.expires_at && (
                <div className="flex justify-between gap-3">
                  <dt className="text-muted-foreground">Until</dt>
                  <dd>
                    <time dateTime={item.expires_at} className="tabular-nums">
                      {localTime(item.expires_at)}
                    </time>
                  </dd>
                </div>
              )}
            </dl>

            {(canMarkUnread || canNavigate) && (
              <SheetFooter className="mt-6 flex-col-reverse gap-2 sm:flex-row sm:justify-between">
                {canMarkUnread && (
                  <Button
                    variant="outline"
                    size="sm"
                    className="gap-1.5"
                    disabled={markingUnread}
                    onClick={() => onMarkUnread?.(item)}
                  >
                    <Mail className="h-4 w-4" /> Mark as unread
                  </Button>
                )}
                {canNavigate && (
                  <Button
                    size="sm"
                    className="gap-1.5"
                    onClick={() => {
                      onOpenChange(false);
                      void navigate(
                        link.search
                          ? { to: link.to, search: link.search }
                          : { to: link.to },
                      );
                    }}
                  >
                    {link.label} <ArrowRight className="h-4 w-4" />
                  </Button>
                )}
              </SheetFooter>
            )}
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
