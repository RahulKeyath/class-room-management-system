import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  BellRing,
  BookOpen,
  CalendarClock,
  CalendarDays,
  DoorOpen,
  GraduationCap,
  LayoutGrid,
  ListTodo,
  Plus,
  School,
  UserRound,
  Users,
  type LucideIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  api,
  apiErrorMessage,
  type DayOfWeek,
  type DayTimetableResponse,
  type TimetableGrid as Grid,
  type TimetablePeriod,
  type TimetableSlot,
} from "@/lib/api";
import { AccessUnavailableNotice } from "@/components/route-guard";
import { ViewSwitcher, type ViewOption } from "@/components/view-switcher";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { isNotYourChild } from "@/modules/gradebook/lib";
import {
  useScopedViewChoice,
  useWardParam,
} from "@/modules/gradebook/student-param";
import {
  DAY_LABELS,
  canBrowseTimetables,
  canManageBellSchedule,
  canManageTimetable,
  toISODate,
} from "../lib";
import { DateNavigator, DayAgenda } from "./day-agenda";
import { PeriodManagerDialog } from "./period-manager-dialog";
import { SlotDialog, type SlotDraft } from "./slot-dialog";
import { TimetableGrid } from "./timetable-grid";

type ViewMode = "section" | "teacher";
// The whole week as a matrix, or one date as a timeline
type Layout = "week" | "day";

// Radix Select reserves the empty string, so "not chosen" needs its own value
const NONE = "none";

function PageHeader({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
      <div className="min-w-0">
        <h1 className="text-2xl font-semibold">{title}</h1>
        <p className="text-sm text-muted-foreground">{description}</p>
      </div>
      {action}
    </div>
  );
}

function SummaryChip({
  icon: Icon,
  children,
}: {
  icon: LucideIcon;
  children: ReactNode;
}) {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-border/80 bg-card px-3 py-1 text-xs font-medium text-muted-foreground">
      <Icon className="h-3.5 w-3.5" />
      {children}
    </span>
  );
}

// What the grid is about: its subject, term and weekly load
function GridSummary({ grid }: { grid: Grid }) {
  const subjects = new Set(grid.slots.map((s) => s.course_id)).size;
  const sections = new Set(grid.slots.map((s) => s.section_id)).size;
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SummaryChip icon={CalendarDays}>
        {grid.term.name}
        {grid.term.is_current && (
          <Badge variant="secondary" className="ml-1 h-4 px-1.5 text-[10px]">
            Current
          </Badge>
        )}
      </SummaryChip>
      <SummaryChip icon={CalendarClock}>
        {grid.slots.length} class{grid.slots.length === 1 ? "" : "es"} / week
      </SummaryChip>
      <SummaryChip icon={BookOpen}>
        {subjects} subject{subjects === 1 ? "" : "s"}
      </SummaryChip>
      {grid.perspective === "section" && grid.section?.room_number && (
        <SummaryChip icon={DoorOpen}>
          Home room {grid.section.room_number}
        </SummaryChip>
      )}
      {grid.perspective === "teacher" && (
        <SummaryChip icon={Users}>
          {sections} section{sections === 1 ? "" : "s"}
        </SummaryChip>
      )}
    </div>
  );
}

function GridSkeleton() {
  return (
    <div className="space-y-2">
      <Skeleton className="h-11 w-full rounded-xl" />
      {Array.from({ length: 6 }, (_, i) => (
        <Skeleton key={i} className="h-[92px] w-full rounded-xl" />
      ))}
    </div>
  );
}

// Switches between the weekly matrix and the daily agenda
function LayoutToggle({
  layout,
  onChange,
}: {
  layout: Layout;
  onChange: (layout: Layout) => void;
}) {
  return (
    <Tabs value={layout} onValueChange={(v) => onChange(v as Layout)}>
      <TabsList>
        <TabsTrigger value="week" className="gap-1.5">
          <LayoutGrid className="h-4 w-4" />
          Weekly Matrix
        </TabsTrigger>
        <TabsTrigger value="day" className="gap-1.5">
          <ListTodo className="h-4 w-4" />
          Daily Agenda
        </TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

function LayoutBar({
  layout,
  onLayoutChange,
  date,
  onDateChange,
}: {
  layout: Layout;
  onLayoutChange: (layout: Layout) => void;
  date: string;
  onDateChange: (date: string) => void;
}) {
  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <LayoutToggle layout={layout} onChange={onLayoutChange} />
      {layout === "day" && (
        <DateNavigator date={date} onChange={onDateChange} />
      )}
    </div>
  );
}

function GridPanel({
  layout = "week",
  grid,
  day,
  dayNotice,
  isLoading,
  error,
  emptyMessage,
  canManage,
  onAdd,
  onEdit,
  onDelete,
}: {
  layout?: Layout;
  grid: Grid | undefined;
  day?: DayTimetableResponse;
  dayNotice?: ReactNode;
  isLoading: boolean;
  error: unknown;
  emptyMessage?: string;
  canManage: boolean;
  onAdd: (day: DayOfWeek, period: TimetablePeriod) => void;
  onEdit: (slot: TimetableSlot) => void;
  onDelete: (slot: TimetableSlot) => void;
}) {
  const shown = layout === "week" ? grid : day;
  let body: ReactNode;
  if (emptyMessage) {
    body = (
      <p className="py-16 text-center text-sm text-muted-foreground">
        {emptyMessage}
      </p>
    );
  } else if (error) {
    body = (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>Timetable unavailable</AlertTitle>
        <AlertDescription>{apiErrorMessage(error)}</AlertDescription>
      </Alert>
    );
  } else if (isLoading || !shown) {
    body = <GridSkeleton />;
  } else if (shown.periods.length === 0) {
    body = (
      <p className="py-16 text-center text-sm text-muted-foreground">
        Your institution has no bell schedule yet. An administrator can add
        periods before classes are scheduled.
      </p>
    );
  } else if (layout === "day" && day) {
    body = (
      <DayAgenda
        day={day}
        canManage={canManage}
        notice={dayNotice}
        onAdd={onAdd}
        onEdit={onEdit}
        onDelete={onDelete}
      />
    );
  } else if (grid) {
    body = (
      <div className="space-y-4">
        <GridSummary grid={grid} />
        <TimetableGrid
          grid={grid}
          canManage={canManage}
          onAdd={onAdd}
          onEdit={onEdit}
          onDelete={onDelete}
        />
      </div>
    );
  }
  return (
    <div className="rounded-2xl border border-border/80 bg-card p-4 shadow-xs sm:p-5">
      {body}
    </div>
  );
}

function DeleteSlotDialog({
  slot,
  onOpenChange,
}: {
  slot: TimetableSlot | null;
  onOpenChange: (open: boolean) => void;
}) {
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: (id: number) => api.deleteTimetableSlot(id),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["timetable"] });
      toast.success("Class removed from the timetable");
      onOpenChange(false);
    },
    onError: (err) => {
      toast.error("Could not remove class", {
        description: apiErrorMessage(err),
      });
    },
  });

  return (
    <AlertDialog open={slot !== null} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Remove this class?</AlertDialogTitle>
          <AlertDialogDescription>
            {slot &&
              `${slot.course_name} for ${slot.class_name} on ${DAY_LABELS[slot.day_of_week]}, ${slot.period_name} will be removed. The period becomes free for the section, ${slot.teacher_name}${slot.room_number ? ` and Room ${slot.room_number}` : ""}.`}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={mutation.isPending}>
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            className={buttonVariants({ variant: "destructive" })}
            disabled={mutation.isPending}
            onClick={(e) => {
              // Stay open until the request settles; success closes it
              e.preventDefault();
              if (slot) mutation.mutate(slot.id);
            }}
          >
            {mutation.isPending ? "Removing…" : "Remove class"}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function TimetableManager({
  initialSectionId,
  initialTeacherId,
  initialTermId,
  initialGradeId,
}: {
  initialSectionId?: string;
  initialTeacherId?: string;
  initialTermId?: string;
  initialGradeId?: string;
} = {}) {
  const { permissions, can } = useAuth();
  const views: ViewOption<TimetableView>[] = [];
  if (canBrowseTimetables(permissions))
    views.push({ value: "school", label: "School Timetable", icon: School });
  if (can("academics.timetable_self"))
    views.push({
      value: "mine",
      label: "My / Ward Timetable",
      icon: CalendarDays,
    });
  // ?scope=self (a learner dashboard's link) opens the account's own
  const [view, setView] = useScopedViewChoice(
    views.map((v) => v.value),
    "mine",
  );

  if (view === undefined) return <AccessUnavailableNotice title="Timetable" />;
  const page =
    view === "school" ? (
      <TimetableBrowser
        initialSectionId={initialSectionId}
        initialTeacherId={initialTeacherId}
        initialTermId={initialTermId}
        initialGradeId={initialGradeId}
      />
    ) : (
      <PersonalTimetable />
    );
  if (views.length < 2) return page;
  // Who browses every timetable and has their own (or a ward's) switches
  return (
    <div className="space-y-4">
      <ViewSwitcher
        views={views}
        value={view}
        onChange={setView}
        label="Timetable view"
      />
      {page}
    </div>
  );
}

type TimetableView = "school" | "mine";

/**
 * Browsing any section's or teacher's week (academics.timetable); with
 * academics.timetable_manage, also scheduling, rescheduling and removing
 * classes and changing the bell schedule.
 */
function TimetableBrowser({
  initialSectionId,
  initialTeacherId,
  initialTermId,
  initialGradeId,
}: {
  initialSectionId?: string;
  initialTeacherId?: string;
  initialTermId?: string;
  initialGradeId?: string;
}) {
  const { user, permissions } = useAuth();
  const institution = user.institution_id;
  const canManage = canManageTimetable(permissions);
  // A teaching account that does not run the timetable opens on its own week
  const isTeacher = hasCapability(permissions, "teaching") && !canManage;

  const [mode, setMode] = useState<ViewMode>(
    initialTeacherId ? "teacher" : isTeacher ? "teacher" : "section",
  );
  const [termId, setTermId] = useState(initialTermId ?? NONE);
  const [gradeId, setGradeId] = useState(initialGradeId ?? NONE);
  const [sectionId, setSectionId] = useState(initialSectionId ?? NONE);
  const [teacherId, setTeacherId] = useState(
    initialTeacherId ?? (isTeacher ? user.id : NONE),
  );
  const [layout, setLayout] = useState<Layout>("week");
  const [date, setDate] = useState(() => toISODate(new Date()));
  const [dialogOpen, setDialogOpen] = useState(false);
  const [bellOpen, setBellOpen] = useState(false);
  const [draft, setDraft] = useState<SlotDraft>({});
  const [deleting, setDeleting] = useState<TimetableSlot | null>(null);
  const canManageBells = canManageBellSchedule(permissions);

  const terms = useQuery({
    queryKey: ["timetable-options", "terms", institution],
    queryFn: api.getAcademicTerms,
  });
  const selectedTerm = termId !== NONE ? Number(termId) : undefined;
  const sections = useQuery({
    queryKey: ["timetable-options", "sections", institution, selectedTerm],
    queryFn: () => api.getSections(selectedTerm),
    enabled: selectedTerm !== undefined,
  });
  const teachers = useQuery({
    queryKey: ["timetable-options", "teachers", institution],
    queryFn: api.getTeachers,
  });
  const courses = useQuery({
    queryKey: ["timetable-options", "courses", institution],
    queryFn: api.getCourses,
    enabled: canManage,
  });

  // Start on the current term, or the most recent one
  useEffect(() => {
    if (termId !== NONE || !terms.data?.length) return;
    const current = terms.data.find((t) => t.is_current) ?? terms.data[0];
    setTermId(String(current.id));
  }, [terms.data, termId]);

  const sortedSections = useMemo(
    () =>
      [...(sections.data ?? [])].sort(
        (a, b) =>
          a.level_order - b.level_order ||
          a.section_name.localeCompare(b.section_name),
      ),
    [sections.data],
  );
  const grades = useMemo(() => {
    const seen = new Map<number, { id: number; name: string }>();
    for (const s of sortedSections) {
      if (!seen.has(s.grade_id))
        seen.set(s.grade_id, { id: s.grade_id, name: s.grade_name });
    }
    return [...seen.values()];
  }, [sortedSections]);
  const gradeSections = sortedSections.filter(
    (s) => String(s.grade_id) === gradeId,
  );

  // Keep a section of the chosen term selected, falling back to its first one
  useEffect(() => {
    if (!sections.data) return;
    if (sortedSections.some((s) => String(s.id) === sectionId)) {
      const match = sortedSections.find((s) => String(s.id) === sectionId);
      if (match && gradeId === NONE) {
        setGradeId(String(match.grade_id));
      }
      return;
    }
    const first = sortedSections[0];
    setGradeId(first ? String(first.grade_id) : NONE);
    setSectionId(first ? String(first.id) : NONE);
  }, [sections.data, sortedSections, sectionId, gradeId]);

  useEffect(() => {
    if (teacherId !== NONE || !teachers.data?.length) return;
    setTeacherId(String(teachers.data[0].id));
  }, [teachers.data, teacherId]);

  const changeGrade = (id: string) => {
    setGradeId(id);
    const first = sortedSections.find((s) => String(s.grade_id) === id);
    setSectionId(first ? String(first.id) : NONE);
  };

  const subjectId = mode === "section" ? sectionId : teacherId;
  const grid = useQuery({
    queryKey: ["timetable", "grid", institution, mode, subjectId, selectedTerm],
    queryFn: () =>
      mode === "section"
        ? api.getTimetableBySection(subjectId, selectedTerm)
        : api.getTimetableByTeacher(subjectId, selectedTerm),
    enabled:
      layout === "week" && subjectId !== NONE && selectedTerm !== undefined,
  });
  // A date's term comes from the date itself, so only the subject is needed
  const day = useQuery({
    queryKey: ["timetable", "day", institution, mode, subjectId, date],
    queryFn: () =>
      api.getDayTimetable(
        date,
        mode === "section"
          ? { sectionId: subjectId }
          : { teacherId: subjectId },
      ),
    enabled: layout === "day" && subjectId !== NONE,
  });
  const active = layout === "week" ? grid : day;

  // Sections belong to one term, so a date in another term has none of their classes
  const dayTerm = day.data?.term;
  const sectionTerm = terms.data?.find((t) => t.id === selectedTerm);
  const dayNotice = mode === "section" &&
    dayTerm &&
    sectionTerm &&
    dayTerm.id !== sectionTerm.id && (
      <Alert>
        <CalendarDays className="h-4 w-4" />
        <AlertTitle>This date is in {dayTerm.name}</AlertTitle>
        <AlertDescription className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <span>
            The selected section belongs to {sectionTerm.name}, so it has no
            classes on this date.
          </span>
          <Button
            size="sm"
            variant="outline"
            onClick={() => setTermId(String(dayTerm.id))}
          >
            Browse {dayTerm.name}
          </Button>
        </AlertDescription>
      </Alert>
    );

  let emptyMessage: string | undefined;
  if (terms.isSuccess && terms.data.length === 0) {
    emptyMessage =
      "No academic terms yet. Create a term under Academics to start scheduling.";
  } else if (
    mode === "section" &&
    sections.isSuccess &&
    sortedSections.length === 0
  ) {
    emptyMessage = "This term has no class sections yet.";
  } else if (
    mode === "teacher" &&
    teachers.isSuccess &&
    teachers.data.length === 0
  ) {
    emptyMessage = "Your institution has no active teachers yet.";
  }

  const openDialog = (next: SlotDraft) => {
    setDraft(next);
    setDialogOpen(true);
  };
  // An empty cell starts from the grid's own section or teacher
  const draftFor = (day?: DayOfWeek, period?: TimetablePeriod): SlotDraft => ({
    day,
    periodId: period?.id,
    sectionId:
      mode === "section" && sectionId !== NONE ? Number(sectionId) : undefined,
    teacherId:
      mode === "teacher" && teacherId !== NONE ? Number(teacherId) : undefined,
  });

  const periods = active.data?.periods ?? [];

  return (
    <div className="space-y-6">
      <PageHeader
        title="Weekly Timetable"
        description={
          canManage
            ? "Build each section's week on your bell schedule. Double bookings are blocked as you schedule."
            : "Browse the weekly schedule of any class section or faculty member."
        }
        action={
          (canManage || canManageBells) && (
            <div className="flex flex-wrap gap-2">
              {canManageBells && (
                <Button variant="outline" onClick={() => setBellOpen(true)}>
                  <BellRing className="h-4 w-4" />
                  Bell Schedule
                </Button>
              )}
              {canManage && (
                <Button
                  onClick={() => openDialog(draftFor())}
                  disabled={periods.length === 0}
                >
                  <Plus className="h-4 w-4" />
                  Add Time Slot
                </Button>
              )}
            </div>
          )
        }
      />

      <div className="flex flex-col gap-3 rounded-2xl border border-border/80 bg-card p-4 shadow-xs lg:flex-row lg:items-end">
        <div className="space-y-1.5">
          <span className="text-xs font-medium text-muted-foreground">
            View
          </span>
          <Tabs value={mode} onValueChange={(v) => setMode(v as ViewMode)}>
            <TabsList>
              <TabsTrigger value="section" className="gap-1.5">
                <GraduationCap className="h-4 w-4" />
                By Class Section
              </TabsTrigger>
              <TabsTrigger value="teacher" className="gap-1.5">
                <UserRound className="h-4 w-4" />
                By Faculty Member
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>

        <div className="grid flex-1 gap-3 sm:grid-cols-3">
          <Control label="Academic term">
            <Select value={termId} onValueChange={setTermId}>
              <SelectTrigger aria-label="Academic term">
                <SelectValue placeholder="Loading terms…" />
              </SelectTrigger>
              <SelectContent>
                {(terms.data ?? []).map((t) => (
                  <SelectItem key={t.id} value={String(t.id)}>
                    {t.name}
                    {t.is_current ? " (current)" : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Control>

          {mode === "section" ? (
            <>
              <Control label="Grade">
                <Select
                  value={gradeId}
                  onValueChange={changeGrade}
                  disabled={grades.length === 0}
                >
                  <SelectTrigger aria-label="Grade">
                    <SelectValue placeholder="No grades" />
                  </SelectTrigger>
                  <SelectContent>
                    {grades.map((g) => (
                      <SelectItem key={g.id} value={String(g.id)}>
                        {g.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Control>
              <Control label="Section">
                <Select
                  value={sectionId}
                  onValueChange={setSectionId}
                  disabled={gradeSections.length === 0}
                >
                  <SelectTrigger aria-label="Section">
                    <SelectValue placeholder="No sections" />
                  </SelectTrigger>
                  <SelectContent>
                    {gradeSections.map((s) => (
                      <SelectItem key={s.id} value={String(s.id)}>
                        Section {s.section_name}
                        {s.status === "archived" ? " (archived)" : ""}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Control>
            </>
          ) : (
            <div className="sm:col-span-2">
              <Control label="Faculty member">
                <Select
                  value={teacherId}
                  onValueChange={setTeacherId}
                  disabled={!teachers.data?.length}
                >
                  <SelectTrigger aria-label="Faculty member">
                    <SelectValue placeholder="No teachers" />
                  </SelectTrigger>
                  <SelectContent>
                    {(teachers.data ?? []).map((t) => (
                      <SelectItem key={t.id} value={String(t.id)}>
                        {t.full_name}
                        {String(t.id) === user.id ? " (you)" : ""}
                        {t.title ? ` · ${t.title}` : ""}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Control>
            </div>
          )}
        </div>
      </div>

      <LayoutBar
        layout={layout}
        onLayoutChange={setLayout}
        date={date}
        onDateChange={setDate}
      />

      <GridPanel
        layout={layout}
        grid={grid.data}
        day={day.data}
        dayNotice={dayNotice}
        isLoading={active.isLoading || terms.isLoading}
        error={terms.error ?? active.error}
        emptyMessage={emptyMessage}
        canManage={canManage}
        onAdd={(day, period) => openDialog(draftFor(day, period))}
        onEdit={(slot) => openDialog({ slot })}
        onDelete={setDeleting}
      />

      {canManage && (
        <>
          <SlotDialog
            open={dialogOpen}
            onOpenChange={setDialogOpen}
            draft={draft}
            periods={periods}
            sections={sortedSections}
            teachers={teachers.data ?? []}
            courses={courses.data ?? []}
          />
          <DeleteSlotDialog
            slot={deleting}
            onOpenChange={(open) => !open && setDeleting(null)}
          />
        </>
      )}
      {canManageBells && (
        <PeriodManagerDialog open={bellOpen} onOpenChange={setBellOpen} />
      )}
    </div>
  );
}

function Control({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="space-y-1.5 min-w-0">
      <span className="text-xs font-medium text-muted-foreground">{label}</span>
      {children}
    </div>
  );
}

// The timetable refuses a child not placed in a class section yet
function isUnplacedChild(err: unknown) {
  const message = err instanceof Error ? err.message : "";
  return (
    message.startsWith("API Error 404") &&
    message.includes("is not placed in a class section")
  );
}

/**
 * The account's own timetable: its teaching week, its own section, or a
 * guardian's ward's section, with a switcher for guardians of more than one
 * placed child.
 */
function PersonalTimetable() {
  const { user } = useAuth();
  // A guardian's chosen ward, carried in ?ward_id= (and remembered in the
  // tab) as on the dashboard, /attendance, /results and /performance. The
  // server ignores it for a student, who always sees their own.
  const [chosen, setStudentId] = useWardParam();
  // A chosen child with no timetable yet (not placed in a section) gives way
  // here to the first child who has one, keeping the choice for other pages
  const [unplaced, setUnplaced] = useState<number>();
  const studentId = chosen !== unplaced ? chosen : undefined;
  const [layout, setLayout] = useState<Layout>("week");
  const [date, setDate] = useState(() => toISODate(new Date()));

  const grid = useQuery({
    queryKey: ["timetable", "my", user.institution_id, studentId],
    queryFn: () => api.getMyTimetable(undefined, studentId),
    enabled: layout === "week",
  });
  const day = useQuery({
    queryKey: ["timetable", "my-day", user.institution_id, studentId, date],
    queryFn: () => api.getMyDayTimetable(date, studentId),
    enabled: layout === "day",
  });
  const active = layout === "week" ? grid : day;

  // A child who is not theirs (a stale link) falls back to the first
  useEffect(() => {
    if (studentId === undefined) return;
    if (isNotYourChild(grid.error) || isNotYourChild(day.error))
      setStudentId(undefined);
    else if (isUnplacedChild(grid.error) || isUnplacedChild(day.error))
      setUnplaced(studentId);
  }, [studentId, grid.error, day.error, setStudentId]);

  const placedWards = (active.data?.wards ?? []).filter(
    (w) => w.section_id !== null,
  );
  // The child chosen, else the one whose section is shown: siblings may share one
  const shownWard =
    placedWards.find((w) => w.student_id === studentId) ??
    placedWards.find((w) => w.section_id === active.data?.section?.id);
  const sectionName = active.data?.section?.class_name;

  return (
    <div className="space-y-6">
      <PageHeader
        title={
          shownWard ? `${shownWard.full_name}'s Timetable` : "My Timetable"
        }
        description={
          sectionName
            ? `${layout === "week" ? "Weekly" : "Daily"} class schedule for ${sectionName}.`
            : `Your ${layout === "week" ? "weekly" : "daily"} class schedule.`
        }
        action={
          placedWards.length > 1 && (
            <div className="w-full sm:w-64">
              <Control label="Child">
                <Select
                  value={String(shownWard?.student_id ?? "")}
                  onValueChange={(v) => setStudentId(Number(v))}
                >
                  <SelectTrigger aria-label="Child">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {placedWards.map((w) => (
                      <SelectItem
                        key={w.student_id}
                        value={String(w.student_id)}
                      >
                        {w.full_name} · {w.class_name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Control>
            </div>
          )
        }
      />
      <LayoutBar
        layout={layout}
        onLayoutChange={setLayout}
        date={date}
        onDateChange={setDate}
      />
      <GridPanel
        layout={layout}
        grid={grid.data}
        day={day.data}
        isLoading={active.isLoading}
        error={active.error}
        canManage={false}
        onAdd={() => {}}
        onEdit={() => {}}
        onDelete={() => {}}
      />
    </div>
  );
}
