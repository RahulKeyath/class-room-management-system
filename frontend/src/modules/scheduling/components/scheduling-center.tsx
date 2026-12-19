import { useState } from "react";
import { useNavigate } from "@tanstack/react-router";
import {
  ArrowRight,
  CalendarCheck,
  CalendarPlus,
  CalendarRange,
  FileCheck2,
  LayoutGrid,
  MapPin,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { ScheduledEventItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { EventDetailSheet } from "./event-detail-sheet";
import { MySchedule } from "./my-schedule";
import { ScheduleBoard } from "./schedule-board";
import { ScheduleComposer, type ComposerPreset } from "./schedule-composer";
import { VenueAvailability } from "./venue-availability";
import { VenuesManager } from "./venues-manager";

type Composer = { editing: ScheduledEventItem | null; preset?: ComposerPreset };

/**
 * The campus events and venues page (/schedules). Everyone with a schedule
 * sees their own events (their classes', their wards', their duties);
 * accounts that browse see the school's event calendar and which rooms and
 * areas are free (exams in them shown only as reserved to those who do not
 * browse exams); accounts that book write events; managers run the
 * campus's venues, which exams are booked into too. Tests and exams live on
 * their own page (/exams). What each part offers follows the account's
 * permissions, never its role.
 */
export function SchedulingCenter({
  wardId,
  onWardChange,
}: {
  /** A guardian's chosen ward (?ward_id=) */
  wardId?: number;
  onWardChange: (id: number | undefined) => void;
}) {
  const { permissions } = useAuth();
  const navigate = useNavigate();
  const browse = hasCapability(permissions, "browseSchedules");
  const book = hasCapability(permissions, "bookSchedules");
  const manage = hasCapability(permissions, "manageScheduling");
  const seesExams = hasCapability(permissions, "viewMyExams");
  const booksExams = hasCapability(permissions, "bookExams");
  // Whoever may browse the calendar lands on it, booking or not
  const [tab, setTab] = useState(browse ? "board" : "my");
  const [composer, setComposer] = useState<Composer | null>(null);
  const [viewing, setViewing] = useState<ScheduledEventItem | null>(null);

  const mine = (
    <MySchedule
      wardId={wardId}
      onWardChange={onWardChange}
      onOpen={setViewing}
    />
  );

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-2xl font-bold tracking-tight text-foreground">
            Campus Events & Venues
          </h1>
          <p className="text-sm text-muted-foreground">
            {manage
              ? "Run the campus's classrooms, halls and areas, book events for anyone and keep the calendar clash-free."
              : book
                ? "Book events for the classes you teach in a free room, and see what is coming up."
                : browse
                  ? "The school's event calendar, and which rooms are free."
                  : "Upcoming campus events, with exactly where and when."}
          </p>
        </div>
        {book && (
          <Button
            className="shrink-0 gap-1.5"
            onClick={() => setComposer({ editing: null })}
          >
            <CalendarPlus className="h-4 w-4" /> New event
          </Button>
        )}
      </div>

      {seesExams && (
        <div
          className="flex flex-col gap-2 rounded-xl border border-violet-500/20 bg-violet-500/5 px-4 py-3 text-sm sm:flex-row sm:items-center sm:justify-between"
          data-testid="exams-callout"
        >
          <p className="flex items-center gap-2 text-foreground">
            <FileCheck2
              className="h-4 w-4 shrink-0 text-violet-600 dark:text-violet-300"
              aria-hidden
            />
            {booksExams
              ? "Looking to schedule a test or examination?"
              : "Tests and examinations have their own page."}
          </p>
          <Button
            variant="ghost"
            size="sm"
            className="h-8 shrink-0 gap-1 self-start text-violet-700 hover:bg-violet-500/10 hover:text-violet-800 sm:self-auto dark:text-violet-300"
            onClick={() => void navigate({ to: "/exams" })}
          >
            Open Examinations <ArrowRight className="h-3.5 w-3.5" />
          </Button>
        </div>
      )}

      {browse ? (
        <Tabs value={tab} onValueChange={setTab} className="space-y-4">
          <TabsList className="flex h-auto w-full flex-wrap justify-start sm:w-auto">
            <TabsTrigger value="my" className="gap-1.5">
              <CalendarCheck className="h-4 w-4" /> My Events
            </TabsTrigger>
            <TabsTrigger value="board" className="gap-1.5">
              <LayoutGrid className="h-4 w-4" /> Event Calendar
            </TabsTrigger>
            <TabsTrigger value="availability" className="gap-1.5">
              <CalendarRange className="h-4 w-4" /> Venue Availability
            </TabsTrigger>
            {manage && (
              <TabsTrigger value="venues" className="gap-1.5">
                <MapPin className="h-4 w-4" /> Manage Venues
              </TabsTrigger>
            )}
          </TabsList>
          <TabsContent value="my">{mine}</TabsContent>
          <TabsContent value="board">
            <ScheduleBoard onOpen={setViewing} />
          </TabsContent>
          <TabsContent value="availability">
            <VenueAvailability
              canBook={book}
              onBook={(preset) => setComposer({ editing: null, preset })}
            />
          </TabsContent>
          {manage && (
            <TabsContent value="venues">
              <VenuesManager />
            </TabsContent>
          )}
        </Tabs>
      ) : (
        mine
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
        onEdit={(item) => {
          setViewing(null);
          setComposer({ editing: item });
        }}
      />
    </div>
  );
}
