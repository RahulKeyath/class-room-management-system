import { useMemo, useState } from "react";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertTriangle,
  CheckCircle2,
  Loader2,
  OctagonAlert,
  Search,
  Timer,
  X,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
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
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  apiErrorMessage,
  type AudienceType,
  type ConflictItem,
  type EventType,
  type RecipientGroup,
  type ScheduleInput,
  type ScheduleOption,
  type ScheduledEventItem,
  type TargetType,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { cn } from "@/lib/utils";
import {
  AUDIENCE_LABELS,
  NOTIFICATIONS_KEY,
  RECIPIENTS_FOR,
  RECIPIENT_LABELS,
} from "@/modules/announcements/lib";
import { useDebouncedValue } from "@/modules/students/lib";
import { useSchedulingDomain } from "../domain";
import {
  EVENT_TYPE_LABELS,
  EVENT_TYPE_TITLES,
  SCHEDULES_KEY,
  VENUE_TYPE_LABELS,
  conflictsFromError,
  formatRange,
  localHm,
  localOffsetISO,
  localYmd,
  scheduleKeys,
  venuePlace,
} from "../lib";

export const MAX_TITLE = 160;
export const MAX_DESCRIPTION = 4000;
const MAX_TARGETS = 50;
const MAX_DAYS = 14;
const NONE = "none";
// The most assessments the API lists at once (ListLinkableAssessments)
const ASSESSMENT_LIMIT = 50;

const MANAGER_AUDIENCES: { value: AudienceType; label: string }[] = [
  { value: "sections", label: AUDIENCE_LABELS.sections },
  { value: "grades", label: AUDIENCE_LABELS.grades },
  { value: "school", label: AUDIENCE_LABELS.school },
  { value: "individuals", label: AUDIENCE_LABELS.individuals },
  { value: "roles", label: AUDIENCE_LABELS.roles },
];
const BOOKER_AUDIENCES: { value: AudienceType; label: string }[] = [
  { value: "sections", label: "My sections" },
  { value: "individuals", label: "My students" },
];

const TARGET_TYPES: Record<AudienceType, TargetType[]> = {
  school: [],
  roles: ["role"],
  grades: ["grade"],
  sections: ["section"],
  individuals: ["student", "user"],
};

type Picked = Pick<ScheduleOption, "id" | "label" | "detail"> & {
  type: TargetType;
};
const key = (t: { type: string; id: number }) => `${t.type}:${t.id}`;

// Quick lengths, in minutes: a test period to a full paper
const DURATIONS = [
  { minutes: 45, label: "45m" },
  { minutes: 60, label: "1h" },
  { minutes: 90, label: "1h 30m" },
  { minutes: 120, label: "2h" },
  { minutes: 180, label: "3h" },
] as const;

/** Where a new booking starts: a venue, a day and a time chosen elsewhere. */
export interface ComposerPreset {
  venueId?: number;
  date?: string;
  start?: string;
  end?: string;
}

function tomorrow(): string {
  const d = new Date();
  d.setDate(d.getDate() + 1);
  return localYmd(d);
}

/** A conflict or warning, one line, with the booking it ran into. */
function ConflictLine({ c }: { c: ConflictItem }) {
  return (
    <li className="text-sm">
      {c.message}
      {c.starts_at && c.ends_at && (
        <span className="block text-xs opacity-80">
          <time dateTime={c.starts_at}>
            {formatRange(c.starts_at, c.ends_at)}
          </time>
        </span>
      )}
    </li>
  );
}

/**
 * Books one of the module's types into a venue, or edits one: an exam or a
 * unit test on the exams page, a campus event on the events page. With the
 * module's manage permission it reaches any audience and assigns any
 * supervisor; with its book permission alone it offers the sections and
 * students the account teaches, supervised by itself (the API holds it to
 * that regardless). What the booking would run into is previewed as it is
 * written, against exams and events alike (rooms are shared): a
 * double-booked venue or supervisor stops publishing; timetable clashes and
 * an over-full venue only warn. A booking a colleague makes first, between
 * the preview and the save, is shown here too.
 */
export function ScheduleComposer({
  editing,
  preset,
  canManage,
  onClose,
}: {
  editing: ScheduledEventItem | null;
  preset?: ComposerPreset;
  canManage: boolean;
  onClose: () => void;
}) {
  const { user, permissions } = useAuth();
  const inst = user.institution_id;
  const client = useQueryClient();
  const domain = useSchedulingDomain();
  const api = domain.client;
  const exams = domain.key === "exams";
  const audiences = canManage ? MANAGER_AUDIENCES : BOOKER_AUDIENCES;
  const confirmed = editing?.status === "scheduled";

  const start = editing ? new Date(editing.starts_at) : null;
  const end = editing ? new Date(editing.ends_at) : null;
  const [eventType, setEventType] = useState<EventType>(
    editing?.event_type ?? domain.types[0],
  );
  const [title, setTitle] = useState(editing?.title ?? "");
  const [description, setDescription] = useState(editing?.description ?? "");
  const [venueId, setVenueId] = useState(
    String(editing?.venue.id ?? preset?.venueId ?? ""),
  );
  const [startDate, setStartDate] = useState(
    start ? localYmd(start) : (preset?.date ?? tomorrow()),
  );
  const [startTime, setStartTime] = useState(
    start ? localHm(start) : (preset?.start ?? "09:00"),
  );
  const [endDate, setEndDate] = useState(
    end ? localYmd(end) : (preset?.date ?? tomorrow()),
  );
  const [endTime, setEndTime] = useState(
    end ? localHm(end) : (preset?.end ?? "10:00"),
  );
  const [audience, setAudience] = useState<AudienceType>(
    editing?.audience_type ?? audiences[0].value,
  );
  const [recipients, setRecipients] = useState<RecipientGroup>(
    editing?.recipient_group ?? RECIPIENTS_FOR[audiences[0].value][0],
  );
  const [selected, setSelected] = useState<Picked[]>(
    (editing?.targets ?? []).map((t) => ({
      type: t.type,
      id: t.id,
      label: t.label || `#${t.id}`,
      detail: "",
    })),
  );
  const [courseId, setCourseId] = useState(
    editing?.course_id ? String(editing.course_id) : NONE,
  );
  const [assessmentId, setAssessmentId] = useState(
    editing?.assessment_id ? String(editing.assessment_id) : NONE,
  );
  const [supervisorId, setSupervisorId] = useState(
    editing?.supervisor_user_id ? String(editing.supervisor_user_id) : NONE,
  );
  const [notify, setNotify] = useState(true);
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim(), 300);
  const [error, setError] = useState<string | null>(null);
  const [raced, setRaced] = useState<ConflictItem[] | null>(null);

  const recipientOptions = RECIPIENTS_FOR[audience].filter(
    (r) => canManage || r !== "all",
  );
  const course = courseId === NONE ? undefined : Number(courseId);

  const venues = useQuery({
    queryKey: scheduleKeys.venues(inst, domain.key, "active"),
    queryFn: () => api.venues(),
    staleTime: 60_000,
  });
  const venueOptions = useMemo(() => {
    const list = venues.data?.venues ?? [];
    // A booking keeps a venue deactivated since
    if (editing && !list.some((v) => v.id === editing.venue.id))
      return [
        ...list,
        { ...editing.venue, notes: "", created_at: "", updated_at: "" },
      ];
    return list;
  }, [venues.data, editing]);
  const venue = venueOptions.find((v) => String(v.id) === venueId);

  const peopleQuery = audience === "individuals" && q.length >= 2 ? q : "";
  const options = useQuery({
    queryKey: scheduleKeys.options(inst, domain.key, peopleQuery, course),
    queryFn: () => api.options(peopleQuery, course),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });
  const targetOptions: Picked[] = useMemo(() => {
    const c = options.data;
    if (!c) return [];
    const as = (type: TargetType, list: ScheduleOption[]) =>
      list.map((o) => ({ ...o, type }));
    switch (audience) {
      case "grades":
        return as("grade", c.grades);
      case "sections":
        return as("section", c.sections);
      case "roles":
        return as("role", c.roles);
      case "individuals":
        return [
          ...as("student", c.students),
          ...(canManage ? as("user", c.users) : []),
        ];
      default:
        return [];
    }
  }, [options.data, audience, canManage]);
  const supervisors = useMemo(() => {
    const list = options.data?.supervisors ?? [];
    if (
      editing?.supervisor_user_id &&
      !list.some((s) => s.id === editing.supervisor_user_id)
    )
      return [
        ...list,
        {
          type: "user",
          id: editing.supervisor_user_id,
          label: editing.supervisor_name,
          detail: "",
        },
      ];
    return list;
  }, [options.data, editing]);

  const chosen = new Set(selected.map(key));
  const toggle = (opt: Picked) =>
    setSelected((prev) =>
      prev.some((p) => key(p) === key(opt))
        ? prev.filter((p) => key(p) !== key(opt))
        : prev.length >= MAX_TARGETS
          ? prev
          : [...prev, opt],
    );
  const chooseAudience = (next: AudienceType) => {
    if (next === audience) return;
    setAudience(next);
    setSelected([]);
    setSearch("");
    const allowed = RECIPIENTS_FOR[next].filter(
      (r) => canManage || r !== "all",
    );
    if (!allowed.includes(recipients)) setRecipients(allowed[0]);
  };
  const chooseStartDate = (value: string) => {
    // The end follows a one-day booking's start
    if (endDate === startDate) setEndDate(value);
    setStartDate(value);
  };
  // A quick length: the end, that long after the start
  const startAt = localOffsetISO(startDate, startTime);
  const chooseDuration = (minutes: number) => {
    if (!startAt) return;
    const end = new Date(Date.parse(startAt) + minutes * 60_000);
    setEndDate(localYmd(end));
    setEndTime(localHm(end));
  };
  // Which assessments the picker holds, when that is not plain: a course's
  // only, or the first page of every course's
  const assessmentHint = !exams
    ? undefined
    : course !== undefined
      ? 'Showing this course\'s assessments; choose "No course" above to pick from another course.'
      : (options.data?.assessments.length ?? 0) >= ASSESSMENT_LIMIT
        ? `Showing the ${ASSESSMENT_LIMIT} most recent active-term assessments; select a course to narrow.`
        : undefined;
  const chooseAssessment = (value: string) => {
    setAssessmentId(value);
    const picked = options.data?.assessments.find(
      (a) => String(a.id) === value,
    );
    if (!picked) return;
    // Its name stands for an empty title
    if (!title.trim()) setTitle(picked.label.slice(0, MAX_TITLE));
    // Its course stands for none (the API refuses another)
    if (picked.course_id !== undefined) setCourseId(String(picked.course_id));
    // Its section (or a manager's, its grade) stands for an audience not yet
    // picked; one chosen on purpose, the whole school included, is kept
    if (editing || selected.length > 0 || audience === "school") return;
    const section = options.data?.sections.find(
      (s) => s.id === picked.section_id,
    );
    const grade = canManage
      ? options.data?.grades.find((g) => g.id === picked.grade_id)
      : undefined;
    const target: Picked | undefined = section
      ? { ...section, type: "section" }
      : grade && { ...grade, type: "grade" };
    if (!target) return;
    chooseAudience(target.type === "section" ? "sections" : "grades");
    setSelected([target]);
  };

  // The booking as it would be sent, or why it cannot be yet
  const startsAt = startAt;
  const endsAt = localOffsetISO(endDate, endTime);
  const minutesLong =
    startsAt && endsAt
      ? Math.round((Date.parse(endsAt) - Date.parse(startsAt)) / 60_000)
      : null;
  const picked = selected.filter((t) =>
    TARGET_TYPES[audience].includes(t.type),
  );
  const problem = !venue
    ? "Choose a venue."
    : !startsAt || !endsAt
      ? "Give it a start and an end."
      : Date.parse(endsAt) <= Date.parse(startsAt)
        ? "It must end after it starts."
        : Date.parse(endsAt) - Date.parse(startsAt) > MAX_DAYS * 86_400_000
          ? "A booking lasts at most 14 days."
          : audience !== "school" && picked.length === 0
            ? "Choose who it is for."
            : null;
  const input: Omit<ScheduleInput, "status" | "notify_recipients"> | null =
    problem
      ? null
      : {
          event_type: eventType,
          title: title.trim() || "Untitled",
          description: description.trim(),
          venue_id: Number(venueId),
          starts_at: startsAt!,
          ends_at: endsAt!,
          audience_type: audience,
          recipient_group: recipients,
          targets: picked.map((t) => ({ type: t.type, id: t.id })),
          course_id: course ?? null,
          assessment_id: assessmentId === NONE ? null : Number(assessmentId),
          supervisor_user_id:
            supervisorId === NONE ? null : Number(supervisorId),
        };
  // Previewed once the form settles (debounced as a string, so a render
  // alone never restarts the wait); the title does not change conflicts
  const previewKey = input
    ? JSON.stringify({ ...input, title: "", description: "" })
    : "";
  const settledKey = useDebouncedValue(previewKey, 400);
  const previewInput = useMemo(
    () =>
      settledKey
        ? (JSON.parse(settledKey) as Omit<
            ScheduleInput,
            "status" | "notify_recipients"
          >)
        : null,
    [settledKey],
  );
  const preview = useQuery({
    queryKey: scheduleKeys.conflicts(inst, domain.key, previewInput),
    queryFn: () =>
      api.checkConflicts({
        ...previewInput!,
        title: title.trim() || "Untitled",
        status: "scheduled",
        exclude_event_id: editing?.id,
      }),
    enabled: previewInput !== null,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const report = previewInput ? preview.data : undefined;
  const blocking = report?.blocking_conflicts ?? [];
  const previewStale = settledKey !== previewKey || preview.isFetching;

  const save = useMutation({
    mutationFn: (body: ScheduleInput) =>
      editing ? api.update(editing.id, body) : api.create(body),
    onSuccess: (item) => {
      toast.success(
        item.status === "draft"
          ? "Draft saved"
          : editing
            ? "Booking updated"
            : `${EVENT_TYPE_LABELS[item.event_type]} scheduled`,
        {
          description: `${item.venue.name} · ${formatRange(item.starts_at, item.ends_at)}`,
        },
      );
      void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
      onClose();
    },
    onError: (err) => {
      const conflicts = conflictsFromError(err);
      if (conflicts) {
        // Someone booked it between the preview and the save
        setRaced(conflicts);
        void client.invalidateQueries({
          queryKey: [...SCHEDULES_KEY, "conflicts"],
        });
        return;
      }
      setError(apiErrorMessage(err));
    },
  });

  const submit = (status: "draft" | "scheduled") => {
    setError(null);
    setRaced(null);
    if (!title.trim()) return setError("Give it a title.");
    if (problem || !input) return setError(problem);
    save.mutate({
      ...input,
      title: title.trim(),
      status,
      notify_recipients: status === "scheduled" ? notify : false,
    });
  };

  const showDraft = !editing || editing.status === "draft";
  const scheduleBlocked = blocking.length > 0 && !previewStale;

  return (
    <Dialog open onOpenChange={(o) => !o && !save.isPending && onClose()}>
      <DialogContent className="max-h-[92vh] w-[calc(100vw-2rem)] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {editing
              ? `Edit ${exams ? EVENT_TYPE_TITLES[eventType].toLowerCase() : "event"}`
              : exams
                ? "Schedule a test or examination"
                : "Book a campus event"}
          </DialogTitle>
          <DialogDescription>
            {canManage
              ? `Any classroom, hall or area, for any audience, with ${exams ? "an invigilator" : "a person in charge"}.`
              : "A free classroom or area, for the sections and students you teach."}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-5">
          {domain.types.length > 1 && (
            <div
              role="radiogroup"
              aria-label="Type"
              className="inline-flex gap-1 rounded-xl bg-muted p-1"
            >
              {domain.types.map((t) => (
                <button
                  key={t}
                  type="button"
                  role="radio"
                  aria-checked={eventType === t}
                  onClick={() => setEventType(t)}
                  className={cn(
                    "rounded-lg px-4 py-1.5 text-sm font-medium transition-colors",
                    eventType === t
                      ? "bg-card text-foreground shadow-sm"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {exams ? EVENT_TYPE_TITLES[t] : EVENT_TYPE_LABELS[t]}
                </button>
              ))}
            </div>
          )}

          <div className="space-y-1.5">
            <div className="flex items-baseline justify-between">
              <Label htmlFor="schedule-title">Title</Label>
              <span className="text-[11px] tabular-nums text-muted-foreground">
                {title.length}/{MAX_TITLE}
              </span>
            </div>
            <Input
              id="schedule-title"
              value={title}
              maxLength={MAX_TITLE}
              onChange={(e) => setTitle(e.target.value.replace(/[\r\n]/g, " "))}
              placeholder={
                exams
                  ? "e.g. Grade 10 Mathematics — Mid-term examination"
                  : "e.g. Annual sports day"
              }
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="schedule-description">
              Instructions (optional)
            </Label>
            <Textarea
              id="schedule-description"
              value={description}
              maxLength={MAX_DESCRIPTION}
              rows={2}
              onChange={(e) => setDescription(e.target.value)}
              placeholder={
                exams
                  ? "What to bring, syllabus covered…"
                  : "What it is, what to bring…"
              }
            />
          </div>

          <div className="space-y-1.5">
            <Label>Venue</Label>
            <Select value={venueId} onValueChange={setVenueId}>
              <SelectTrigger aria-label="Venue">
                <SelectValue
                  placeholder={
                    venues.isPending
                      ? "Loading venues…"
                      : "Choose a room or area"
                  }
                />
              </SelectTrigger>
              <SelectContent>
                {venueOptions.map((v) => (
                  <SelectItem key={v.id} value={String(v.id)}>
                    {v.name}
                    <span className="ml-1 text-xs text-muted-foreground">
                      · {VENUE_TYPE_LABELS[v.venue_type]}
                      {venuePlace(v) ? ` · ${venuePlace(v)}` : ""} · seats{" "}
                      {v.capacity}
                    </span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {venues.data && venueOptions.length === 0 && (
              <p className="text-xs text-muted-foreground">
                No active venues yet.{" "}
                {hasCapability(permissions, "manageScheduling")
                  ? "Add one under Events › Manage Venues."
                  : "Ask your scheduling office to add one."}
              </p>
            )}
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <fieldset className="space-y-1.5">
              <legend className="text-sm font-medium">Starts</legend>
              <div className="flex gap-2">
                <Input
                  type="date"
                  aria-label="Start date"
                  value={startDate}
                  onChange={(e) => chooseStartDate(e.target.value)}
                />
                <Input
                  type="time"
                  aria-label="Start time"
                  value={startTime}
                  onChange={(e) => setStartTime(e.target.value)}
                  className="w-32"
                />
              </div>
            </fieldset>
            <fieldset className="space-y-1.5">
              <legend className="text-sm font-medium">Ends</legend>
              <div className="flex gap-2">
                <Input
                  type="date"
                  aria-label="End date"
                  value={endDate}
                  min={startDate || undefined}
                  onChange={(e) => setEndDate(e.target.value)}
                />
                <Input
                  type="time"
                  aria-label="End time"
                  value={endTime}
                  onChange={(e) => setEndTime(e.target.value)}
                  className="w-32"
                />
              </div>
            </fieldset>
          </div>
          <div
            role="group"
            aria-label="Duration"
            className="-mt-2 flex flex-wrap items-center gap-1.5"
          >
            <Timer className="h-3.5 w-3.5 text-muted-foreground" aria-hidden />
            {DURATIONS.map((d) => (
              <button
                key={d.minutes}
                type="button"
                aria-pressed={minutesLong === d.minutes}
                disabled={!startAt}
                onClick={() => chooseDuration(d.minutes)}
                className={cn(
                  "rounded-full border px-2.5 py-0.5 text-xs tabular-nums transition-colors disabled:opacity-50",
                  minutesLong === d.minutes
                    ? "border-primary bg-primary/10 font-medium text-primary"
                    : "text-muted-foreground hover:bg-muted",
                )}
              >
                {d.label}
              </button>
            ))}
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Who it is for</legend>
            <div
              role="radiogroup"
              aria-label="Audience"
              className="flex flex-wrap gap-1.5"
            >
              {audiences.map((a) => (
                <button
                  key={a.value}
                  type="button"
                  role="radio"
                  aria-checked={audience === a.value}
                  onClick={() => chooseAudience(a.value)}
                  className={cn(
                    "rounded-full border px-3 py-1.5 text-sm transition-colors",
                    audience === a.value
                      ? "border-primary bg-primary text-primary-foreground"
                      : "hover:bg-muted",
                  )}
                >
                  {a.label}
                </button>
              ))}
            </div>
            {recipientOptions.length > 1 && (
              <div
                role="radiogroup"
                aria-label="Recipient group"
                className="flex flex-wrap gap-1.5"
              >
                {recipientOptions.map((r) => (
                  <button
                    key={r}
                    type="button"
                    role="radio"
                    aria-checked={recipients === r}
                    onClick={() => setRecipients(r)}
                    className={cn(
                      "rounded-full border px-3 py-1 text-xs transition-colors",
                      recipients === r
                        ? "border-foreground/70 bg-foreground/5 font-medium"
                        : "text-muted-foreground hover:bg-muted",
                    )}
                  >
                    {RECIPIENT_LABELS[r]}
                  </button>
                ))}
              </div>
            )}
          </fieldset>

          {audience !== "school" && (
            <div className="space-y-2">
              {selected.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {selected.map((t) => (
                    <Badge
                      key={key(t)}
                      variant="secondary"
                      className="gap-1 pr-1 font-normal"
                    >
                      {t.label}
                      <button
                        type="button"
                        className="rounded-sm p-0.5 hover:bg-muted-foreground/20"
                        aria-label={`Remove ${t.label}`}
                        onClick={() => toggle(t)}
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </Badge>
                  ))}
                </div>
              )}
              {audience === "individuals" && (
                <div className="relative">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder={
                      canManage
                        ? "Search students or staff by name"
                        : "Search your students by name"
                    }
                    aria-label="Search people"
                    className="pl-9"
                  />
                </div>
              )}
              <div className="max-h-48 overflow-y-auto rounded-xl border p-1">
                {options.isPending ? (
                  <p className="flex items-center gap-2 px-3 py-4 text-sm text-muted-foreground">
                    <Loader2 className="h-4 w-4 animate-spin" /> Loading…
                  </p>
                ) : options.isError ? (
                  <p className="px-3 py-4 text-sm text-destructive">
                    {apiErrorMessage(options.error)}
                  </p>
                ) : targetOptions.length === 0 ? (
                  <p className="px-3 py-4 text-sm text-muted-foreground">
                    {audience === "individuals"
                      ? q.length < 2
                        ? "Type two or more letters to find people."
                        : "No one matches."
                      : audience === "sections" && !canManage
                        ? "You do not teach any active sections."
                        : "Nothing to choose from."}
                  </p>
                ) : (
                  targetOptions.map((opt) => (
                    <label
                      key={key(opt)}
                      className="flex cursor-pointer items-center gap-3 rounded-lg px-3 py-2 hover:bg-muted/60"
                    >
                      <Checkbox
                        checked={chosen.has(key(opt))}
                        onCheckedChange={() => toggle(opt)}
                        aria-label={opt.label}
                      />
                      <span className="min-w-0">
                        <span className="block truncate text-sm">
                          {opt.label}
                        </span>
                        {opt.detail && (
                          <span className="block truncate text-[11px] text-muted-foreground">
                            {opt.detail}
                          </span>
                        )}
                      </span>
                    </label>
                  ))
                )}
              </div>
            </div>
          )}

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>Course (optional)</Label>
              <Select
                value={courseId}
                onValueChange={(v) => {
                  // The assessment was the old course's (none lists every
                  // course's again); the title and audience stay as written
                  setCourseId(v);
                  setAssessmentId(NONE);
                }}
              >
                <SelectTrigger aria-label="Course">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>No course</SelectItem>
                  {(options.data?.courses ?? []).map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.label}
                    </SelectItem>
                  ))}
                  {editing?.course_id &&
                    !options.data?.courses.some(
                      (c) => c.id === editing.course_id,
                    ) && (
                      <SelectItem value={String(editing.course_id)}>
                        {editing.course_name}
                      </SelectItem>
                    )}
                </SelectContent>
              </Select>
            </div>
            {/* An exam's assessment may come first, filling in its course */}
            {(exams || course !== undefined) &&
              ((options.data?.assessments.length ?? 0) > 0 ||
                assessmentId !== NONE) && (
                <div className="space-y-1.5">
                  <Label>Linked gradebook assessment (optional)</Label>
                  <Select value={assessmentId} onValueChange={chooseAssessment}>
                    <SelectTrigger
                      aria-label="Assessment"
                      aria-describedby={
                        assessmentHint ? "assessment-hint" : undefined
                      }
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={NONE}>None</SelectItem>
                      {(options.data?.assessments ?? []).map((a) => (
                        <SelectItem key={a.id} value={String(a.id)}>
                          {a.label}
                          <span className="ml-1 text-xs text-muted-foreground">
                            · {a.detail}
                          </span>
                        </SelectItem>
                      ))}
                      {editing?.assessment_id &&
                        !options.data?.assessments.some(
                          (a) => a.id === editing.assessment_id,
                        ) && (
                          <SelectItem value={String(editing.assessment_id)}>
                            {editing.assessment_title}
                          </SelectItem>
                        )}
                    </SelectContent>
                  </Select>
                  {assessmentHint && (
                    <p
                      id="assessment-hint"
                      className="text-[11px] text-muted-foreground"
                    >
                      {assessmentHint}
                    </p>
                  )}
                </div>
              )}
            <div className="space-y-1.5">
              <Label>{domain.copy.supervisor}</Label>
              <Select value={supervisorId} onValueChange={setSupervisorId}>
                <SelectTrigger aria-label="Supervisor">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>No one assigned</SelectItem>
                  {supervisors.map((s) => (
                    <SelectItem key={s.id} value={String(s.id)}>
                      {s.label}
                      {s.detail && (
                        <span className="ml-1 text-xs text-muted-foreground">
                          · {s.detail}
                        </span>
                      )}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              {!canManage && (
                <p className="text-[11px] text-muted-foreground">
                  {exams
                    ? "You can invigilate yourself; others are assigned by the exam office."
                    : "You can take charge yourself; others are assigned by the scheduling office."}
                </p>
              )}
            </div>
          </div>

          <div className="flex items-center justify-between gap-3 rounded-xl border bg-muted/20 p-3">
            <div>
              <Label htmlFor="schedule-notify">Notify recipients</Label>
              <p className="text-xs text-muted-foreground">
                {confirmed
                  ? "Tell them of the change; a new time or room is shown as unread news."
                  : "Students and parents get an alert once it is scheduled. Drafts notify no one."}
              </p>
            </div>
            <Switch
              id="schedule-notify"
              checked={notify}
              onCheckedChange={setNotify}
            />
          </div>

          <section
            aria-label="Conflict check"
            aria-live="polite"
            className="space-y-2"
          >
            {problem ? (
              <p className="text-xs text-muted-foreground">{problem}</p>
            ) : preview.isError ? (
              <p className="text-xs text-destructive">
                {apiErrorMessage(preview.error)}
              </p>
            ) : !report ? (
              <p className="flex items-center gap-2 text-xs text-muted-foreground">
                <Loader2 className="h-3.5 w-3.5 animate-spin" />{" "}
                {domain.copy.checking}
              </p>
            ) : (
              <div className={cn("space-y-2", previewStale && "opacity-60")}>
                {blocking.length > 0 && (
                  <Alert variant="destructive" data-testid="blocking-conflicts">
                    <OctagonAlert className="h-4 w-4" />
                    <AlertTitle>Double booked</AlertTitle>
                    <AlertDescription>
                      <ul className="space-y-1">
                        {blocking.map((c, i) => (
                          <ConflictLine key={i} c={c} />
                        ))}
                      </ul>
                    </AlertDescription>
                  </Alert>
                )}
                {report.advisories.length > 0 && (
                  <Alert
                    data-testid="advisories"
                    className="border-amber-500/40 bg-amber-500/5 text-amber-900 dark:text-amber-200"
                  >
                    <AlertTriangle className="h-4 w-4" />
                    <AlertTitle>Worth a look</AlertTitle>
                    <AlertDescription>
                      <ul className="space-y-1">
                        {report.advisories.map((c, i) => (
                          <ConflictLine key={i} c={c} />
                        ))}
                      </ul>
                    </AlertDescription>
                  </Alert>
                )}
                {blocking.length === 0 && report.advisories.length === 0 && (
                  <p className="flex items-center gap-1.5 text-xs text-emerald-700 dark:text-emerald-300">
                    <CheckCircle2 className="h-3.5 w-3.5" />{" "}
                    {domain.copy.allClear}
                  </p>
                )}
                <p
                  className={cn(
                    "text-[11px] tabular-nums",
                    report.expected_headcount > report.venue_capacity
                      ? "font-medium text-amber-700 dark:text-amber-300"
                      : "text-muted-foreground",
                  )}
                  data-testid="seat-estimate"
                >
                  Estimated ~{report.expected_headcount}{" "}
                  {exams ? "candidates" : "attending"} · {venue?.name} seats{" "}
                  {report.venue_capacity}
                </p>
              </div>
            )}
          </section>

          {raced && (
            <Alert variant="destructive" data-testid="race-conflict">
              <OctagonAlert className="h-4 w-4" />
              <AlertTitle>Just booked by someone else</AlertTitle>
              <AlertDescription>
                <p className="text-sm">
                  The slot was taken while you were writing. Pick another time
                  or room.
                </p>
                <ul className="mt-1 space-y-1">
                  {raced.map((c, i) => (
                    <ConflictLine key={i} c={c} />
                  ))}
                </ul>
              </AlertDescription>
            </Alert>
          )}
          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="ghost" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          {showDraft && (
            <Button
              variant="outline"
              onClick={() => submit("draft")}
              disabled={save.isPending}
            >
              {exams ? "Save as draft" : "Save draft"}
            </Button>
          )}
          <Button
            onClick={() => submit("scheduled")}
            disabled={save.isPending || scheduleBlocked}
            title={
              scheduleBlocked ? "Resolve the double booking first" : undefined
            }
          >
            {save.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            {confirmed
              ? "Save changes"
              : exams
                ? notify
                  ? "Publish & notify"
                  : "Publish"
                : "Schedule now"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
