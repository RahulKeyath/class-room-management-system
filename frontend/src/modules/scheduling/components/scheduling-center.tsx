import { useState } from "react";
import {
  CalendarCheck,
  CalendarPlus,
  CalendarRange,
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
 * The schedules page. Everyone with a schedule sees their own (their
 * classes', their wards', their duties); accounts that browse see the
 * school's board and which rooms and areas are free; accounts that book
 * write bookings; managers run the campus's venues. What each part offers
 * follows the account's permissions, never its role.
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
  const browse = hasCapability(permissions, "browseSchedules");
  const book = hasCapability(permissions, "bookSchedules");
  const manage = hasCapability(permissions, "manageScheduling");
  const [tab, setTab] = useState(book ? "board" : "my");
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
            Exams & Events
          </h1>
          <p className="text-sm text-muted-foreground">
            {manage
              ? "Book halls, classrooms and campus areas, assign invigilators and keep the calendar clash-free."
              : book
                ? "Schedule tests for the classes you teach in a free room, and see what is coming up."
                : browse
                  ? "The school's test, exam and event calendar, and which rooms are free."
                  : "Upcoming tests, exams and events, with exactly where and when."}
          </p>
        </div>
        {book && (
          <Button
            className="shrink-0 gap-1.5"
            onClick={() => setComposer({ editing: null })}
          >
            <CalendarPlus className="h-4 w-4" /> New booking
          </Button>
        )}
      </div>

      {browse ? (
        <Tabs value={tab} onValueChange={setTab} className="space-y-4">
          <TabsList className="flex h-auto w-full flex-wrap justify-start sm:w-auto">
            <TabsTrigger value="my" className="gap-1.5">
              <CalendarCheck className="h-4 w-4" /> My Schedule
            </TabsTrigger>
            <TabsTrigger value="board" className="gap-1.5">
              <LayoutGrid className="h-4 w-4" /> Schedule Board
            </TabsTrigger>
            <TabsTrigger value="availability" className="gap-1.5">
              <CalendarRange className="h-4 w-4" /> Room Availability
            </TabsTrigger>
            {manage && (
              <TabsTrigger value="venues" className="gap-1.5">
                <MapPin className="h-4 w-4" /> Campus Venues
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
