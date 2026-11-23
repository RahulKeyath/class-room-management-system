import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { AlertTriangle, CheckCircle2, Loader2 } from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  api,
  apiErrorMessage,
  type CheckConflictPayload,
  type Course,
  type CreateSlotPayload,
  type DayOfWeek,
  type Section,
  type Teacher,
  type TimetablePeriod,
  type TimetableSlot,
} from "@/lib/api";
import { useDebouncedValue } from "@/modules/students/lib";
import { ALL_DAYS, DAY_LABELS, timeRange } from "../lib";

// Radix Select reserves the empty string, so "not chosen" needs its own value
const NONE = "none";

// What the dialog opens with: an existing slot to edit, or an empty cell and the grid's subject
export interface SlotDraft {
  slot?: TimetableSlot;
  day?: DayOfWeek;
  periodId?: number;
  sectionId?: number;
  teacherId?: number;
}

interface SlotDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  draft: SlotDraft;
  periods: TimetablePeriod[];
  sections: Section[];
  teachers: Teacher[];
  courses: Course[];
}

function Field({
  id,
  label,
  hint,
  children,
}: {
  id: string;
  label: string;
  hint?: string;
  children: ReactNode;
}) {
  return (
    <div className="space-y-1.5 min-w-0">
      <Label htmlFor={id}>{label}</Label>
      {children}
      {hint && <p className="text-[11px] text-muted-foreground">{hint}</p>}
    </div>
  );
}

function idOrNone(id: number | undefined) {
  return id !== undefined ? String(id) : NONE;
}

/**
 * Schedules a class, or reschedules one when the draft carries a slot. Every
 * change is checked against the timetable as it is made, so clashes show up
 * before the form is submitted.
 */
export function SlotDialog({
  open,
  onOpenChange,
  draft,
  periods,
  sections,
  teachers,
  courses,
}: SlotDialogProps) {
  const queryClient = useQueryClient();
  const editing = draft.slot;

  const [sectionId, setSectionId] = useState(NONE);
  const [day, setDay] = useState(NONE);
  const [periodId, setPeriodId] = useState(NONE);
  const [courseId, setCourseId] = useState(NONE);
  const [teacherId, setTeacherId] = useState(NONE);
  const [room, setRoom] = useState("");

  const sectionRoom = (id: string) =>
    sections.find((s) => String(s.id) === id)?.room_number ?? "";

  // Start from the draft each time the dialog opens
  useEffect(() => {
    if (!open) return;
    const slot = draft.slot;
    const section = idOrNone(slot?.section_id ?? draft.sectionId);
    setSectionId(section);
    setDay(idOrNone(slot?.day_of_week ?? draft.day));
    setPeriodId(idOrNone(slot?.period_id ?? draft.periodId));
    setCourseId(idOrNone(slot?.course_id));
    setTeacherId(idOrNone(slot?.teacher_id ?? draft.teacherId));
    setRoom(slot ? slot.room_number : sectionRoom(section));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, draft]);

  // A section's home room follows the section unless the room was changed by hand
  const changeSection = (id: string) => {
    if (room === "" || room === sectionRoom(sectionId))
      setRoom(sectionRoom(id));
    setSectionId(id);
  };

  const teachingPeriods = periods.filter((p) => !p.is_break);
  const activeCourses = courses.filter(
    (c) => c.status === "active" || String(c.id) === courseId,
  );
  const activeSections = sections.filter(
    (s) => s.status === "active" || String(s.id) === sectionId,
  );

  const debouncedRoom = useDebouncedValue(room.trim());
  const checkPayload: CheckConflictPayload | null =
    sectionId !== NONE && day !== NONE && periodId !== NONE
      ? {
          section_id: Number(sectionId),
          day_of_week: Number(day) as DayOfWeek,
          period_id: Number(periodId),
          teacher_id: teacherId !== NONE ? Number(teacherId) : undefined,
          room_number: debouncedRoom || undefined,
          exclude_slot_id: editing?.id,
        }
      : null;
  const conflicts = useQuery({
    queryKey: ["timetable", "conflicts", checkPayload],
    queryFn: () => api.checkTimetableConflict(checkPayload!),
    enabled: open && checkPayload !== null,
    placeholderData: keepPreviousData,
    staleTime: 0,
  });
  const clashes =
    checkPayload !== null ? (conflicts.data?.conflicts ?? []) : [];

  const mutation = useMutation({
    mutationFn: (payload: CreateSlotPayload) =>
      editing
        ? api.updateTimetableSlot(editing.id, payload)
        : api.createTimetableSlot(payload),
    onSuccess: async (slot) => {
      await queryClient.invalidateQueries({ queryKey: ["timetable"] });
      toast.success(editing ? "Class rescheduled" : "Class scheduled", {
        description: `${slot.course_name} · ${DAY_LABELS[slot.day_of_week]}, ${slot.period_name}`,
      });
      onOpenChange(false);
    },
    onError: (err) => {
      toast.error(
        editing ? "Could not reschedule class" : "Could not schedule class",
        { description: apiErrorMessage(err) },
      );
      // Someone else may have just taken the slot; show what it clashes with now
      conflicts.refetch();
    },
  });

  const ready =
    sectionId !== NONE &&
    day !== NONE &&
    periodId !== NONE &&
    courseId !== NONE &&
    teacherId !== NONE &&
    room.trim().length <= 50;

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    if (!ready) return;
    mutation.mutate({
      section_id: Number(sectionId),
      day_of_week: Number(day) as DayOfWeek,
      period_id: Number(periodId),
      course_id: Number(courseId),
      teacher_id: Number(teacherId),
      room_number: room.trim(),
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl max-h-[90vh] overflow-y-auto">
        <form onSubmit={handleSubmit} className="space-y-5">
          <DialogHeader>
            <DialogTitle>
              {editing ? "Reschedule class" : "Schedule a class"}
            </DialogTitle>
            <DialogDescription>
              A section, teacher or room can only be booked once per period.
              Clashes are checked as you fill in the form.
            </DialogDescription>
          </DialogHeader>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <Field id="slot-section" label="Class section">
                <Select value={sectionId} onValueChange={changeSection}>
                  <SelectTrigger id="slot-section">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE} disabled>
                      {activeSections.length > 0
                        ? "Choose a section"
                        : "No active sections this term"}
                    </SelectItem>
                    {activeSections.map((s) => (
                      <SelectItem key={s.id} value={String(s.id)}>
                        {s.grade_name} • Section {s.section_name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            </div>
            <Field id="slot-day" label="Day">
              <Select value={day} onValueChange={setDay}>
                <SelectTrigger id="slot-day">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE} disabled>
                    Choose a day
                  </SelectItem>
                  {ALL_DAYS.map((d) => (
                    <SelectItem key={d} value={String(d)}>
                      {DAY_LABELS[d]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field id="slot-period" label="Period">
              <Select value={periodId} onValueChange={setPeriodId}>
                <SelectTrigger id="slot-period">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE} disabled>
                    {teachingPeriods.length > 0
                      ? "Choose a period"
                      : "No periods in the bell schedule"}
                  </SelectItem>
                  {teachingPeriods.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)}>
                      {p.name} · {timeRange(p.start_time, p.end_time)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field id="slot-course" label="Subject">
              <Select value={courseId} onValueChange={setCourseId}>
                <SelectTrigger id="slot-course">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE} disabled>
                    {activeCourses.length > 0
                      ? "Choose a subject"
                      : "No active subjects in the catalog"}
                  </SelectItem>
                  {activeCourses.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name} · {c.code}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field id="slot-teacher" label="Teacher">
              <Select value={teacherId} onValueChange={setTeacherId}>
                <SelectTrigger id="slot-teacher">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE} disabled>
                    {teachers.length > 0
                      ? "Choose a teacher"
                      : "No active teachers"}
                  </SelectItem>
                  {teachers.map((t) => (
                    <SelectItem key={t.id} value={String(t.id)}>
                      {t.full_name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <div className="sm:col-span-2">
              <Field
                id="slot-room"
                label="Room"
                hint="Defaults to the section's home room. Leave empty if no room is booked."
              >
                <Input
                  id="slot-room"
                  maxLength={50}
                  placeholder="e.g. 402 or Lab 2"
                  value={room}
                  onChange={(e) => setRoom(e.target.value)}
                />
              </Field>
            </div>
          </div>

          <ConflictStatus
            checking={checkPayload !== null && conflicts.isFetching}
            checked={checkPayload !== null && conflicts.isSuccess}
            failed={checkPayload !== null && conflicts.isError}
            messages={clashes.map((c) => c.message)}
          />

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              disabled={!ready || clashes.length > 0 || mutation.isPending}
            >
              {mutation.isPending
                ? "Saving…"
                : editing
                  ? "Save changes"
                  : "Schedule class"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ConflictStatus({
  checking,
  checked,
  failed,
  messages,
}: {
  checking: boolean;
  checked: boolean;
  failed: boolean;
  messages: string[];
}) {
  if (messages.length > 0) {
    return (
      <Alert variant="destructive">
        <AlertTriangle className="h-4 w-4" />
        <AlertTitle>
          {messages.length === 1
            ? "Scheduling conflict"
            : `${messages.length} scheduling conflicts`}
        </AlertTitle>
        <AlertDescription>
          <ul className="mt-1 list-disc space-y-0.5 pl-4">
            {messages.map((m) => (
              <li key={m}>{m}</li>
            ))}
          </ul>
        </AlertDescription>
      </Alert>
    );
  }
  if (checking) {
    return (
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <Loader2 className="h-3.5 w-3.5 animate-spin" />
        Checking availability…
      </p>
    );
  }
  if (failed) {
    return (
      <p className="flex items-center gap-2 text-xs text-muted-foreground">
        <AlertTriangle className="h-3.5 w-3.5" />
        Could not check for clashes; they will still be caught when you save.
      </p>
    );
  }
  if (checked) {
    return (
      <p className="flex items-center gap-2 text-xs text-success">
        <CheckCircle2 className="h-3.5 w-3.5" />
        No clashes with the timetable for the choices made so far.
      </p>
    );
  }
  return null;
}
