import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  CheckCircle2,
  Loader2,
  Pencil,
  Send,
  Trash2,
  XCircle,
} from "lucide-react";
import { toast } from "sonner";

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Textarea } from "@/components/ui/textarea";
import { apiErrorMessage, type ScheduledEventItem } from "@/lib/api";
import { cn } from "@/lib/utils";
import { NOTIFICATIONS_KEY } from "@/modules/announcements/lib";
import { useSchedulingDomain } from "../domain";
import {
  EVENT_TYPE_CLASSES,
  EVENT_TYPE_LABELS,
  SCHEDULES_KEY,
  STATUS_CLASSES,
  STATUS_LABELS,
  VENUE_TYPE_LABELS,
  formatDuration,
  formatRange,
  hasStarted,
  targetSummary,
  venuePlace,
} from "../lib";

// The viewer's own zone, which every time on the sheet is shown in
const VIEWER_ZONE = (() => {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch {
    return "";
  }
})();

const MAX_REASON = 255;

function Row({
  label,
  children,
}: {
  label: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex justify-between gap-4">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-right">{children}</dd>
    </div>
  );
}

/**
 * One booking in full: its exact day, times and length, venue, course,
 * supervisor and audience. An account that may change it (can_edit) edits,
 * confirms a draft, marks a held booking completed, or cancels it with a
 * reason; one that may delete it (can_delete) removes it for good, which
 * retracts its notification.
 */
export function EventDetailSheet({
  item,
  onClose,
  onEdit,
}: {
  item: ScheduledEventItem | null;
  onClose: () => void;
  onEdit: (item: ScheduledEventItem) => void;
}) {
  const client = useQueryClient();
  const domain = useSchedulingDomain();
  const { noun, Noun } = domain.copy;
  // What the last action returned, while the lists refresh
  const [updated, setUpdated] = useState<ScheduledEventItem | null>(null);
  const [cancelling, setCancelling] = useState(false);
  const [reason, setReason] = useState("");
  const [notify, setNotify] = useState(true);
  const [deleting, setDeleting] = useState(false);
  const reset = () => {
    setUpdated(null);
    setCancelling(false);
    setReason("");
    setNotify(true);
    setDeleting(false);
  };

  // The sheet stays mounted: whatever it held is forgotten as soon as it is
  // given another booking, a newer copy of it, or none (closed), so neither
  // a result nor a half-written cancellation outlives the booking it was for
  const itemKey = item ? `${item.id}:${item.updated_at}` : null;
  const [trackedKey, setTrackedKey] = useState(itemKey);
  if (trackedKey !== itemKey) {
    setTrackedKey(itemKey);
    reset();
  }
  // The last result stands for the booking only while it is the same one
  // and at least as fresh as what the page holds
  const shown =
    updated &&
    item &&
    updated.id === item.id &&
    Date.parse(updated.updated_at) >= Date.parse(item.updated_at)
      ? updated
      : item;
  const close = () => {
    reset();
    onClose();
  };

  const refresh = (next: ScheduledEventItem) => {
    setUpdated(next);
    void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
    void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
  };
  const status = useMutation({
    mutationFn: (to: "scheduled" | "completed") =>
      domain.client.setStatus(shown!.id, to),
    onSuccess: (next) => {
      toast.success(
        next.status === "completed"
          ? "Marked completed"
          : domain.key === "exams"
            ? `${Noun} published`
            : "Booking confirmed",
      );
      refresh(next);
    },
    onError: (err) =>
      toast.error("Could not change it", {
        description: apiErrorMessage(err),
      }),
  });
  const cancel = useMutation({
    mutationFn: () => domain.client.cancel(shown!.id, reason.trim(), notify),
    onSuccess: (next) => {
      toast.success("Cancelled", {
        description:
          shown?.status === "scheduled" && notify
            ? "Everyone it was for has been told."
            : undefined,
      });
      setCancelling(false);
      setReason("");
      refresh(next);
    },
    onError: (err) =>
      toast.error("Could not cancel it", {
        description: apiErrorMessage(err),
      }),
  });

  const remove = useMutation({
    mutationFn: () => domain.client.remove(shown!.id),
    onSuccess: () => {
      toast.success(`${Noun} deleted`, {
        description: "Its notification has been retracted.",
      });
      void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
      close();
    },
    onError: (err) =>
      toast.error("Could not delete it", {
        description: apiErrorMessage(err),
      }),
  });

  const open = shown?.status === "draft" || shown?.status === "scheduled";
  const busy = status.isPending || cancel.isPending || remove.isPending;
  const editable = Boolean(shown?.can_edit && open);

  return (
    <Sheet open={item !== null} onOpenChange={(o) => !o && close()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-lg">
        {shown && (
          <>
            <SheetHeader className="space-y-2 text-left">
              <div className="flex flex-wrap gap-1.5">
                <Badge
                  variant="outline"
                  className={EVENT_TYPE_CLASSES[shown.event_type]}
                >
                  {EVENT_TYPE_LABELS[shown.event_type]}
                </Badge>
                <Badge
                  variant="outline"
                  className={STATUS_CLASSES[shown.status]}
                  data-testid="event-status"
                >
                  {STATUS_LABELS[shown.status]}
                </Badge>
              </div>
              <SheetTitle
                className={cn(
                  "break-words text-xl leading-snug",
                  shown.status === "cancelled" && "line-through",
                )}
              >
                {shown.title}
              </SheetTitle>
              <SheetDescription>
                <time dateTime={shown.starts_at} data-testid="event-when">
                  {formatRange(shown.starts_at, shown.ends_at)}
                </time>
              </SheetDescription>
            </SheetHeader>

            {shown.description && (
              <p className="mt-5 whitespace-pre-wrap break-words text-sm leading-relaxed">
                {shown.description}
              </p>
            )}

            <dl className="mt-5 space-y-2 rounded-xl border bg-muted/30 p-3 text-sm">
              <Row label="Starts">
                <time dateTime={shown.starts_at} className="tabular-nums">
                  {new Date(shown.starts_at).toLocaleString(undefined, {
                    dateStyle: "full",
                    timeStyle: "short",
                  })}
                </time>
              </Row>
              <Row label="Ends">
                <time dateTime={shown.ends_at} className="tabular-nums">
                  {new Date(shown.ends_at).toLocaleString(undefined, {
                    dateStyle: "full",
                    timeStyle: "short",
                  })}
                </time>
              </Row>
              <Row label="Duration">
                <span className="tabular-nums" data-testid="event-duration">
                  {formatDuration(shown.starts_at, shown.ends_at)}
                </span>
                {VIEWER_ZONE && (
                  <span className="block text-xs text-muted-foreground">
                    Times in {VIEWER_ZONE.replace(/_/g, " ")}
                  </span>
                )}
              </Row>
              <Row label="Venue">
                {shown.venue.name}
                <span className="block text-xs text-muted-foreground">
                  {[
                    VENUE_TYPE_LABELS[shown.venue.venue_type],
                    venuePlace(shown.venue),
                    `seats ${shown.venue.capacity}`,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </span>
              </Row>
              <Row label="For">{targetSummary(shown)}</Row>
              {shown.course_name && (
                <Row label="Course">{shown.course_name}</Row>
              )}
              {shown.assessment_title && (
                <Row label="Assessment">{shown.assessment_title}</Row>
              )}
              {shown.supervisor_name && (
                <Row label={domain.copy.supervisor}>
                  {shown.supervisor_name}
                </Row>
              )}
              {shown.created_by_name && (
                <Row label="Booked by">{shown.created_by_name}</Row>
              )}
              {shown.status === "cancelled" && (
                <Row label="Cancelled">
                  {shown.cancelled_at && (
                    <time dateTime={shown.cancelled_at}>
                      {new Date(shown.cancelled_at).toLocaleString(undefined, {
                        dateStyle: "medium",
                        timeStyle: "short",
                      })}
                    </time>
                  )}
                  {shown.cancellation_reason && (
                    <span className="block text-xs text-muted-foreground">
                      {shown.cancellation_reason}
                    </span>
                  )}
                </Row>
              )}
            </dl>

            {(editable || shown.can_delete) && (
              <div className="mt-6 flex flex-wrap gap-2">
                {editable && (
                  <Button
                    variant="outline"
                    className="gap-1.5"
                    disabled={busy}
                    onClick={() => {
                      reset();
                      onEdit(shown);
                    }}
                  >
                    <Pencil className="h-4 w-4" /> Edit
                  </Button>
                )}
                {editable && shown.status === "draft" && (
                  <Button
                    className="gap-1.5"
                    disabled={busy}
                    onClick={() => status.mutate("scheduled")}
                  >
                    {status.isPending ? (
                      <Loader2 className="h-4 w-4 animate-spin" />
                    ) : (
                      <Send className="h-4 w-4" />
                    )}
                    {domain.copy.confirm}
                  </Button>
                )}
                {editable &&
                  shown.status === "scheduled" &&
                  hasStarted(shown) && (
                    <Button
                      variant="outline"
                      className="gap-1.5"
                      disabled={busy}
                      onClick={() => status.mutate("completed")}
                    >
                      <CheckCircle2 className="h-4 w-4" /> Mark completed
                    </Button>
                  )}
                {editable && (
                  <Button
                    variant="outline"
                    className="gap-1.5 text-destructive hover:text-destructive"
                    disabled={busy}
                    onClick={() => setCancelling(true)}
                  >
                    <XCircle className="h-4 w-4" /> Cancel {noun}
                  </Button>
                )}
                {shown.can_delete && (
                  <Button
                    variant="ghost"
                    className="gap-1.5 text-destructive hover:bg-destructive/10 hover:text-destructive"
                    disabled={busy}
                    onClick={() => setDeleting(true)}
                  >
                    <Trash2 className="h-4 w-4" /> Delete permanently
                  </Button>
                )}
              </div>
            )}

            <AlertDialog
              open={deleting}
              onOpenChange={(o) =>
                !o && !remove.isPending && setDeleting(false)
              }
            >
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>
                    Permanently delete “{shown.title}”?
                  </AlertDialogTitle>
                  <AlertDialogDescription>
                    {domain.copy.deleteWarning}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel disabled={remove.isPending}>
                    Keep it
                  </AlertDialogCancel>
                  <AlertDialogAction
                    className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                    disabled={remove.isPending}
                    onClick={(e) => {
                      e.preventDefault();
                      remove.mutate();
                    }}
                  >
                    {remove.isPending && (
                      <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    )}
                    Delete permanently
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>

            <AlertDialog
              open={cancelling}
              onOpenChange={(o) =>
                !o && !cancel.isPending && setCancelling(false)
              }
            >
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>Cancel “{shown.title}”?</AlertDialogTitle>
                  <AlertDialogDescription>
                    {shown.status === "scheduled"
                      ? `${shown.venue.name} is freed at once. It stays on ${domain.copy.listedOn}, marked cancelled.`
                      : "The draft will be cancelled and can no longer be edited."}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <div className="space-y-3">
                  <div className="space-y-1.5">
                    <Label htmlFor="cancel-reason">Reason (optional)</Label>
                    <Textarea
                      id="cancel-reason"
                      rows={2}
                      maxLength={MAX_REASON}
                      value={reason}
                      onChange={(e) =>
                        setReason(e.target.value.replace(/[\r\n]/g, " "))
                      }
                      placeholder="e.g. Moved to next week"
                    />
                  </div>
                  {shown.status === "scheduled" && (
                    <label className="flex items-center gap-2 text-sm">
                      <Checkbox
                        checked={notify}
                        onCheckedChange={(v) => setNotify(v === true)}
                        aria-label="Notify recipients"
                      />
                      Tell everyone it was for
                    </label>
                  )}
                </div>
                <AlertDialogFooter>
                  <AlertDialogCancel disabled={cancel.isPending}>
                    Keep it
                  </AlertDialogCancel>
                  <AlertDialogAction
                    className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
                    disabled={cancel.isPending}
                    onClick={(e) => {
                      e.preventDefault();
                      cancel.mutate();
                    }}
                  >
                    {cancel.isPending && (
                      <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    )}
                    Cancel {noun}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}
