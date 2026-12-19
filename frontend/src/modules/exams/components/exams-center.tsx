import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  CalendarPlus,
  CalendarRange,
  ClipboardList,
  FileCheck2,
  UserCheck,
} from "lucide-react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { apiErrorMessage, type ScheduledEventItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import {
  EXAMS_DOMAIN,
  SchedulingDomainContext,
} from "@/modules/scheduling/domain";
import { scheduleKeys } from "@/modules/scheduling/lib";
import { EventDetailSheet } from "@/modules/scheduling/components/event-detail-sheet";
import {
  ScheduleComposer,
  type ComposerPreset,
} from "@/modules/scheduling/components/schedule-composer";
import { VenueAvailability } from "@/modules/scheduling/components/venue-availability";
import { DEFAULT_BOARD_FILTERS, type BoardFilters } from "../lib";
import { ExamDateSheet } from "./exam-date-sheet";
import { ExamSummaryStrip } from "./exam-summary-strip";

type Composer = { editing: ScheduledEventItem | null; preset?: ComposerPreset };

/**
 * The examinations page (/exams): tests and exams, apart from campus
 * events, booked into the same classrooms and halls.
 *
 * - Learners and guardians (exams.self alone) get a focused view: their
 *   figures and their own date sheet, and no way to change anything (the
 *   API refuses them every write and the board regardless).
 * - Accounts that browse (exams.view, exams.book, exams.manage) get the
 *   examination board, their own duties and schedule, and hall
 *   availability; those that book schedule, edit and delete exams (their
 *   own, unless managing).
 *
 * What each part offers follows the account's permissions, never its role.
 */
export function ExamsCenter({
  wardId,
  onWardChange,
  openEventId,
  onEventOpened,
}: {
  /** A guardian's chosen ward (?ward_id=) */
  wardId?: number;
  onWardChange: (id: number | undefined) => void;
  /** An exam to open on arrival (?event=) */
  openEventId?: number;
  /** The exam asked for was opened (or could not be) */
  onEventOpened?: () => void;
}) {
  const { user, permissions } = useAuth();
  const browse = hasCapability(permissions, "browseExams");
  const book = hasCapability(permissions, "bookExams");
  const manage = hasCapability(permissions, "manageExams");
  const [tab, setTab] = useState("board");
  const [filters, setFilters] = useState<BoardFilters>(DEFAULT_BOARD_FILTERS);
  // The account's own date sheet's (its status never draft)
  const [selfFilters, setSelfFilters] = useState<BoardFilters>(
    DEFAULT_BOARD_FILTERS,
  );
  const [composer, setComposer] = useState<Composer | null>(null);
  const [viewing, setViewing] = useState<ScheduledEventItem | null>(null);

  // A deep link opens its exam once loaded (the API holds it to the
  // account's reach: not found otherwise)
  const linked = useQuery({
    queryKey: scheduleKeys.detail(
      user.institution_id,
      "exams",
      openEventId ?? 0,
    ),
    queryFn: () => EXAMS_DOMAIN.client.get(openEventId!),
    enabled: openEventId !== undefined,
    retry: false,
  });
  const handled = useRef<number | undefined>(undefined);
  useEffect(() => {
    if (openEventId === undefined) {
      // The link was cleared once handled: the same exam may be linked again
      // (its alert opened twice), and opens again
      handled.current = undefined;
      return;
    }
    if (handled.current === openEventId) return;
    if (linked.data) {
      handled.current = openEventId;
      setViewing(linked.data);
      onEventOpened?.();
    } else if (linked.isError) {
      handled.current = openEventId;
      toast.error("That exam could not be opened", {
        description: apiErrorMessage(linked.error),
      });
      onEventOpened?.();
    }
  }, [openEventId, linked.data, linked.isError, linked.error, onEventOpened]);

  const edit = (item: ScheduledEventItem) => {
    setViewing(null);
    setComposer({ editing: item });
  };
  // A figure shows the board as it counts: every other filter reset, so
  // nothing set before (a type, a hall, a search) hides what it promised
  const showBoard = (next: Partial<BoardFilters>) => {
    setFilters({ ...DEFAULT_BOARD_FILTERS, ...next });
    setTab("board");
  };
  // A learner's or guardian's figure, the same for their own date sheet
  const showSelf = (next: Partial<BoardFilters>) => {
    setSelfFilters({ ...DEFAULT_BOARD_FILTERS, ...next });
    if (browse) setTab("mine");
  };
  const selfSheet = (
    <ExamDateSheet
      mode="self"
      filters={selfFilters}
      onFiltersChange={setSelfFilters}
      wardId={wardId}
      onWardChange={onWardChange}
      onOpen={setViewing}
      onEdit={edit}
    />
  );

  return (
    <SchedulingDomainContext.Provider value={EXAMS_DOMAIN}>
      <div className="mx-auto max-w-5xl space-y-6">
        <header className="flex flex-col gap-4 rounded-2xl border bg-gradient-to-br from-primary/[0.06] via-background to-violet-500/[0.05] p-5 sm:flex-row sm:items-end sm:justify-between sm:p-6">
          <div className="flex min-w-0 items-start gap-3">
            <span className="hidden h-11 w-11 shrink-0 items-center justify-center rounded-xl border border-violet-500/20 bg-violet-500/10 text-violet-700 sm:flex dark:text-violet-300">
              <FileCheck2 className="h-5 w-5" aria-hidden />
            </span>
            <div className="min-w-0">
              <h1 className="text-2xl font-bold tracking-tight text-foreground">
                {browse
                  ? "Examinations & Tests"
                  : "Exams & Assessment Schedule"}
              </h1>
              <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
                {manage
                  ? "Coordinate examination halls, invigilation rosters and published date sheets."
                  : book
                    ? "Schedule tests for the classes you teach in a free room, and keep track of your invigilation."
                    : browse
                      ? "The school's examination board, and which halls are free."
                      : "Your confirmed test and examination timetable, with exactly where and when."}
              </p>
            </div>
          </div>
          {book && (
            <Button
              className="shrink-0 gap-1.5"
              onClick={() => setComposer({ editing: null })}
            >
              <CalendarPlus className="h-4 w-4" />
              {manage ? "Schedule exam" : "Schedule test"}
            </Button>
          )}
        </header>

        <ExamSummaryStrip
          scope={browse ? "board" : "self"}
          wardId={browse ? undefined : wardId}
          onOpen={setViewing}
          onShowUpcoming={() =>
            (browse ? showBoard : showSelf)({
              status: "scheduled",
              preset: "upcoming",
            })
          }
          onShowToday={
            browse ? () => showBoard({ preset: "today" }) : undefined
          }
          onShowDrafts={
            browse
              ? () => showBoard({ status: "draft", preset: "all" })
              : undefined
          }
          onShowWeek={
            browse
              ? undefined
              : () => showSelf({ status: "scheduled", preset: "week" })
          }
          onShowCompleted={
            browse
              ? undefined
              : () => showSelf({ status: "completed", preset: "all" })
          }
        />

        {browse ? (
          <Tabs value={tab} onValueChange={setTab} className="space-y-4">
            <TabsList className="flex h-auto w-full flex-wrap justify-start sm:w-auto">
              <TabsTrigger value="board" className="gap-1.5">
                <ClipboardList className="h-4 w-4" /> Exam Board
              </TabsTrigger>
              <TabsTrigger value="mine" className="gap-1.5">
                <UserCheck className="h-4 w-4" /> My Duty & Schedule
              </TabsTrigger>
              <TabsTrigger value="halls" className="gap-1.5">
                <CalendarRange className="h-4 w-4" /> Hall Availability
              </TabsTrigger>
            </TabsList>
            <TabsContent value="board">
              <ExamDateSheet
                mode="board"
                filters={filters}
                onFiltersChange={setFilters}
                onOpen={setViewing}
                onEdit={edit}
              />
            </TabsContent>
            <TabsContent value="mine">{selfSheet}</TabsContent>
            <TabsContent value="halls">
              <VenueAvailability
                canBook={book}
                onBook={(preset) => setComposer({ editing: null, preset })}
              />
            </TabsContent>
          </Tabs>
        ) : (
          selfSheet
        )}

        {composer && (
          <ScheduleComposer
            key={composer.editing?.id ?? "new"}
            editing={composer.editing}
            preset={composer.preset}
            canManage={manage}
            onClose={() => setComposer(null)}
          />
        )}
        <EventDetailSheet
          item={viewing}
          onClose={() => setViewing(null)}
          onEdit={edit}
        />
      </div>
    </SchedulingDomainContext.Provider>
  );
}
