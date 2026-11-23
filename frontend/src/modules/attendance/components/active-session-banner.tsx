import { BellRing, ClipboardCheck, DoorOpen, Sunrise } from "lucide-react";

import { Button } from "@/components/ui/button";
import type { ActiveAttendanceSession } from "@/lib/api";
import { cn } from "@/lib/utils";
import { sectionLabel } from "../lib";

/**
 * The class a teacher can take attendance for right now: the lecture under
 * way on their timetable, or else their homeroom. One click opens its roster.
 */
export function ActiveSessionBanner({
  session,
  isOpen,
  onTake,
}: {
  session: ActiveAttendanceSession;
  isOpen: boolean; // its roster is already the one shown
  onTake: (session: ActiveAttendanceSession) => void;
}) {
  if (!session.has_active_session || !session.section_id) return null;

  const isPeriod = session.type === "period";
  const section = sectionLabel(
    session.class_name ?? "",
    session.section_name ?? "",
  );
  const Icon = isPeriod ? BellRing : Sunrise;

  return (
    <div
      className={cn(
        "flex flex-col gap-4 rounded-2xl border p-4 shadow-xs sm:flex-row sm:items-center sm:justify-between sm:p-5",
        isPeriod
          ? "border-emerald-500/30 bg-emerald-500/10"
          : "border-sky-500/30 bg-sky-500/10",
      )}
    >
      <div className="flex min-w-0 items-start gap-3">
        <span
          className={cn(
            "relative mt-0.5 flex h-10 w-10 shrink-0 items-center justify-center rounded-xl text-white",
            isPeriod ? "bg-emerald-600" : "bg-sky-600",
          )}
        >
          <Icon className="h-5 w-5" />
          {isPeriod && (
            <span className="absolute -right-0.5 -top-0.5 flex h-3 w-3">
              <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-emerald-400 opacity-75" />
              <span className="relative inline-flex h-3 w-3 rounded-full border-2 border-background bg-emerald-500" />
            </span>
          )}
        </span>
        <div className="min-w-0">
          <p className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
            {isPeriod ? "Happening now" : "Homeroom"}
          </p>
          <p className="mt-0.5 font-medium">
            {isPeriod ? (
              <>
                {session.period_name} ({session.course_name}) is currently
                active
                {session.room_number && <> in Room {session.room_number}</>}.
              </>
            ) : (
              <>
                You are class teacher of {section}. Daily attendance is ready to
                take.
              </>
            )}
          </p>
          <p className="mt-0.5 flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
            <span>{section}</span>
            {isPeriod && session.start_time && (
              <>
                <span>·</span>
                <span>
                  {session.start_time} – {session.end_time}
                </span>
              </>
            )}
            {!isPeriod && session.room_number && (
              <>
                <span>·</span>
                <span className="inline-flex items-center gap-1">
                  <DoorOpen className="h-3.5 w-3.5" />
                  Room {session.room_number}
                </span>
              </>
            )}
          </p>
        </div>
      </div>
      <Button
        className="shrink-0"
        disabled={isOpen}
        onClick={() => onTake(session)}
      >
        <ClipboardCheck className="mr-1.5 h-4 w-4" />
        {isOpen ? "Roster open below" : "Take Class Attendance"}
      </Button>
    </div>
  );
}
