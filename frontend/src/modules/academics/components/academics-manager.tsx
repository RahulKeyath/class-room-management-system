import { useMemo, useState } from "react";
import { Link } from "@tanstack/react-router";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  AlertCircle,
  CalendarDays,
  CalendarRange,
  DoorOpen,
  GraduationCap,
  Eye,
  Layers,
  MoreHorizontal,
  Pencil,
  Plus,
  Trash2,
  UserCheck,
  Users,
  type LucideIcon,
} from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  api,
  apiErrorMessage,
  type AcademicTerm,
  type GradeOverview,
  type Section,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn, initials } from "@/lib/utils";
import {
  CapacityBar,
  DeleteGradeDialog,
  DeleteSectionDialog,
  EditGradeDialog,
  EditSectionDialog,
  NewGradeDialog,
  NewSectionDialog,
  NewTermDialog,
  ViewDetailsDialog,
  type DetailsTarget,
} from "./academic-dialogs";

const STATUS_LABELS: Record<AcademicTerm["status"], string> = {
  active: "Active",
  upcoming: "Upcoming",
  archived: "Archived",
};

type ItemAction = "view" | "edit" | "delete";

// Dialogs opened from the menu read their record from here; the action is
// cleared on close while the record stays so the closing animation keeps content
interface ActionTarget {
  item: DetailsTarget;
  action: ItemAction | null;
}

function ItemActionsMenu({
  label,
  noun,
  isAdmin,
  onAction,
  sectionId,
}: {
  label: string;
  noun: string;
  isAdmin: boolean;
  onAction: (action: ItemAction) => void;
  sectionId?: number;
}) {
  return (
    // Non-modal so the dialog it opens does not inherit a locked pointer state
    <DropdownMenu modal={false}>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          size="icon"
          className="h-8 w-8 shrink-0"
          aria-label={`Actions for ${label}`}
        >
          <MoreHorizontal className="h-4 w-4" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => onAction("view")}>
          <Eye className="h-4 w-4" />
          View Details
        </DropdownMenuItem>
        {noun === "Section" && sectionId && (
          <DropdownMenuItem asChild>
            <Link
              to="/timetable"
              search={{ sectionId: String(sectionId) }}
              className="flex items-center gap-2 cursor-pointer"
            >
              <CalendarDays className="h-4 w-4" />
              Timetable Allocation
            </Link>
          </DropdownMenuItem>
        )}
        {isAdmin && (
          <>
            <DropdownMenuItem onSelect={() => onAction("edit")}>
              <Pencil className="h-4 w-4" />
              Edit {noun}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              className="text-destructive focus:text-destructive"
              onSelect={() => onAction("delete")}
            >
              <Trash2 className="h-4 w-4" />
              Delete {noun}
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

// Term dates are calendar dates, so they must not shift with the viewer's timezone
function formatDate(date: string) {
  return new Date(`${date}T00:00:00Z`).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
    timeZone: "UTC",
  });
}

function MetricCard({
  label,
  value,
  hint,
  icon: Icon,
}: {
  label: string;
  value: string;
  hint: string;
  icon: LucideIcon;
}) {
  return (
    <div className="p-4 rounded-2xl bg-card border border-border/80 shadow-xs">
      <div className="flex items-start justify-between gap-2 mb-2">
        <span className="text-xs font-semibold text-muted-foreground uppercase tracking-wider leading-tight min-w-0 break-words">
          {label}
        </span>
        <div className="h-8 w-8 rounded-xl bg-primary/10 text-primary flex items-center justify-center shrink-0">
          <Icon className="h-4 w-4" />
        </div>
      </div>
      <div className="text-2xl font-bold text-foreground tabular-nums">
        {value}
      </div>
      <p className="text-[11px] text-muted-foreground mt-1">{hint}</p>
    </div>
  );
}

function SectionCard({
  section,
  isAdmin,
  onAction,
}: {
  section: Section;
  isAdmin: boolean;
  onAction: (action: ItemAction) => void;
}) {
  return (
    <div className="rounded-xl border border-border/70 bg-background p-3 space-y-3 min-w-0">
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-semibold text-foreground truncate">
          Section {section.section_name}
        </span>
        <div className="flex items-center gap-1 shrink-0 -my-1 -mr-1.5">
          {section.status === "archived" ? (
            <Badge variant="secondary">Archived</Badge>
          ) : (
            section.room_number && (
              <Badge variant="outline" className="gap-1 font-normal">
                <DoorOpen className="h-3 w-3" />
                Room {section.room_number}
              </Badge>
            )
          )}
          <ItemActionsMenu
            label={`${section.grade_name} Section ${section.section_name}`}
            noun="Section"
            isAdmin={isAdmin}
            onAction={onAction}
            sectionId={section.id}
          />
        </div>
      </div>

      <CapacityBar
        enrolled={section.enrolled_count}
        capacity={section.capacity}
      />

      <div className="flex items-center gap-2 min-w-0">
        <Avatar className="h-6 w-6 shrink-0">
          <AvatarFallback className="text-[10px] font-semibold">
            {section.teacher_name ? initials(section.teacher_name) : "–"}
          </AvatarFallback>
        </Avatar>
        <span
          className={cn(
            "text-xs truncate",
            section.teacher_name
              ? "text-foreground"
              : "text-muted-foreground italic",
          )}
        >
          {section.teacher_name ?? "No class teacher"}
        </span>
      </div>
    </div>
  );
}

function GradeCard({
  grade,
  isAdmin,
  onAddSection,
  onAction,
}: {
  grade: GradeOverview;
  isAdmin: boolean;
  onAddSection?: () => void;
  onAction: (action: ItemAction, item: DetailsTarget) => void;
}) {
  const count = grade.sections.length;

  return (
    <section className="rounded-2xl bg-card border border-border/80 shadow-xs p-4 space-y-3 min-w-0">
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <h2 className="text-sm font-semibold text-foreground truncate">
            {grade.name}
          </h2>
          <p className="text-xs text-muted-foreground truncate">
            {grade.curriculum} · {count} {count === 1 ? "section" : "sections"}
          </p>
        </div>
        <div className="flex items-center shrink-0">
          {onAddSection && (
            <Button
              variant="ghost"
              size="icon"
              className="h-8 w-8 shrink-0"
              title={`Add a section to ${grade.name}`}
              aria-label={`Add a section to ${grade.name}`}
              onClick={onAddSection}
            >
              <Plus className="h-4 w-4" />
            </Button>
          )}
          <ItemActionsMenu
            label={grade.name}
            noun="Grade"
            isAdmin={isAdmin}
            onAction={(action) => onAction(action, { type: "grade", grade })}
          />
        </div>
      </div>
      {count > 0 ? (
        <div className="grid gap-2.5 sm:grid-cols-2">
          {grade.sections.map((section) => (
            <SectionCard
              key={section.id}
              section={section}
              isAdmin={isAdmin}
              onAction={(action) =>
                onAction(action, { type: "section", section })
              }
            />
          ))}
        </div>
      ) : (
        <p className="text-xs text-muted-foreground rounded-xl border border-dashed border-border/70 px-3 py-4 text-center">
          No sections in this term
        </p>
      )}
    </section>
  );
}

export function AcademicsManager() {
  const { user, can } = useAuth();
  const queryClient = useQueryClient();
  // Changing terms, grades and sections needs academics.manage; anyone else
  // who may open the page reads it
  const isAdmin = can("academics.manage");

  const [termId, setTermId] = useState<number | undefined>();
  const [dialog, setDialog] = useState<"term" | "grade" | "section" | null>(
    null,
  );
  const [sectionGradeId, setSectionGradeId] = useState<number | undefined>();
  const [target, setTarget] = useState<ActionTarget | null>(null);

  const { data, isLoading, isError, error, refetch } = useQuery({
    queryKey: ["academics", "overview", user.institution_id, termId],
    queryFn: () => api.getAcademicOverview(termId),
    placeholderData: keepPreviousData,
  });

  const setCurrent = useMutation({
    mutationFn: api.setCurrentAcademicTerm,
    onSuccess: async (term) => {
      await queryClient.invalidateQueries({ queryKey: ["academics"] });
      toast.success(`${term.name} is now the current term`);
    },
    onError: (err) => {
      toast.error("Could not change the current term", {
        description: apiErrorMessage(err),
      });
    },
  });

  const metrics = useMemo(() => {
    const sections = (data?.grades ?? [])
      .flatMap((g) => g.sections)
      .filter((s) => s.status === "active");
    const enrolled = sections.reduce((sum, s) => sum + s.enrolled_count, 0);
    const capacity = sections.reduce((sum, s) => sum + s.capacity, 0);
    const assigned = sections.filter((s) => s.teacher_id !== null);
    return {
      sections: sections.length,
      gradesWithSections: new Set(sections.map((s) => s.grade_id)).size,
      enrolled,
      capacity,
      utilization: capacity > 0 ? Math.round((enrolled / capacity) * 100) : 0,
      teachers: new Set(assigned.map((s) => s.teacher_id)).size,
      assignedSections: assigned.length,
    };
  }, [data]);

  if (isLoading) {
    return (
      <div className="space-y-6">
        <Skeleton className="h-16 w-full rounded-2xl" />
        <div className="grid gap-3 grid-cols-2 lg:grid-cols-4">
          {[0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-28 rounded-2xl" />
          ))}
        </div>
        <Skeleton className="h-64 w-full rounded-2xl" />
      </div>
    );
  }

  if (isError || !data) {
    return (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>Could not load the academic structure</AlertTitle>
        <AlertDescription className="space-y-2">
          <p>{apiErrorMessage(error)}</p>
          <Button variant="outline" size="sm" onClick={() => refetch()}>
            Try again
          </Button>
        </AlertDescription>
      </Alert>
    );
  }

  const selected = data.selected_term;
  const openTerms = data.terms.filter((t) => t.status !== "archived");
  const canAddSection = isAdmin && openTerms.length > 0;
  // New sections go to the viewed term, unless it is archived and closed to them
  const defaultSectionTerm =
    selected && selected.status !== "archived"
      ? selected.id
      : (data.current_term?.id ?? openTerms[0]?.id);
  const nextLevelOrder =
    Math.max(0, ...data.grades.map((g) => g.level_order)) + 1;

  const openSectionDialog = (gradeId?: number) => {
    setSectionGradeId(gradeId);
    setDialog("section");
  };

  return (
    <div className="space-y-6">
      {/* ── Header & Context Bar ─────────────────────────────── */}
      <div className="flex flex-col xl:flex-row xl:items-center justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-2xl font-bold tracking-tight text-foreground">
            Academic Structure
          </h1>
          <p className="text-sm text-muted-foreground">
            Terms, grade levels, and class sections for your institution.
          </p>
        </div>
        {isAdmin && (
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              disabled={!canAddSection || data.grades.length === 0}
              onClick={() => openSectionDialog()}
            >
              <Plus className="h-4 w-4" />
              New Section
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setDialog("grade")}
            >
              <Plus className="h-4 w-4" />
              New Grade
            </Button>
            <Button
              size="sm"
              variant="outline"
              onClick={() => setDialog("term")}
            >
              <Plus className="h-4 w-4" />
              New Term
            </Button>
            <Button size="sm" variant="outline" asChild className="gap-1.5">
              <Link to="/timetable">
                <CalendarDays className="h-4 w-4" />
                Timetable
              </Link>
            </Button>
          </div>
        )}
      </div>

      {selected ? (
        <div className="p-3 sm:p-4 rounded-2xl bg-card border border-border/80 shadow-xs flex flex-col sm:flex-row sm:items-center gap-3">
          <div className="flex items-center gap-2 min-w-0 flex-1">
            <CalendarRange className="h-4 w-4 text-muted-foreground shrink-0" />
            <Select
              value={String(selected.id)}
              onValueChange={(v) => setTermId(Number(v))}
            >
              <SelectTrigger
                className="h-9 w-full sm:w-72"
                aria-label="Academic term"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {data.terms.map((term) => (
                  <SelectItem key={term.id} value={String(term.id)}>
                    {term.name}
                    {term.is_current
                      ? " — Current"
                      : ` — ${STATUS_LABELS[term.status]}`}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <Badge variant={selected.is_current ? "default" : "secondary"}>
              {selected.is_current
                ? "Current term"
                : STATUS_LABELS[selected.status]}
            </Badge>
            <span>
              {formatDate(selected.start_date)} –{" "}
              {formatDate(selected.end_date)}
            </span>
            {isAdmin &&
              !selected.is_current &&
              selected.status !== "archived" && (
                <Button
                  size="sm"
                  variant="outline"
                  className="h-7 text-xs"
                  disabled={setCurrent.isPending}
                  onClick={() => setCurrent.mutate(selected.id)}
                >
                  Make current
                </Button>
              )}
          </div>
        </div>
      ) : (
        <Alert>
          <CalendarRange className="h-4 w-4" />
          <AlertTitle>No academic terms yet</AlertTitle>
          <AlertDescription>
            {isAdmin
              ? "Create a term to start adding class sections."
              : "Your administrator has not set up any academic terms."}
          </AlertDescription>
        </Alert>
      )}

      {/* ── Key Metrics ──────────────────────────────────────── */}
      <div className="grid gap-3 grid-cols-2 lg:grid-cols-4">
        <MetricCard
          label="Sections"
          value={metrics.sections.toLocaleString()}
          hint={selected ? `Cohorts in ${selected.name}` : "No term selected"}
          icon={Layers}
        />
        <MetricCard
          label="Grade Levels"
          value={data.grades.length.toLocaleString()}
          hint={`${metrics.gradesWithSections} with sections this term`}
          icon={GraduationCap}
        />
        <MetricCard
          label="Capacity Used"
          value={`${metrics.utilization}%`}
          hint={`${metrics.enrolled.toLocaleString()} of ${metrics.capacity.toLocaleString()} seats filled`}
          icon={Users}
        />
        <MetricCard
          label="Homeroom Teachers"
          value={metrics.teachers.toLocaleString()}
          hint={`Covering ${metrics.assignedSections} of ${metrics.sections} sections`}
          icon={UserCheck}
        />
      </div>

      {/* ── Academic Grid ────────────────────────────────────── */}
      {data.grades.length > 0 ? (
        <div className="grid gap-4 lg:grid-cols-2 items-start">
          {data.grades.map((grade) => (
            <GradeCard
              key={grade.id}
              grade={grade}
              isAdmin={isAdmin}
              onAction={(action, item) => setTarget({ item, action })}
              onAddSection={
                canAddSection ? () => openSectionDialog(grade.id) : undefined
              }
            />
          ))}
        </div>
      ) : (
        <Alert>
          <GraduationCap className="h-4 w-4" />
          <AlertTitle>No grade levels yet</AlertTitle>
          <AlertDescription>
            {isAdmin
              ? "Create a grade level to organize your class sections."
              : "Your administrator has not set up any grade levels."}
          </AlertDescription>
        </Alert>
      )}

      {target && (
        <TargetDialogs
          target={target}
          isAdmin={isAdmin}
          onClose={() => setTarget({ ...target, action: null })}
        />
      )}

      {isAdmin && (
        <>
          <NewTermDialog
            open={dialog === "term"}
            onOpenChange={(open) => setDialog(open ? "term" : null)}
          />
          <NewGradeDialog
            open={dialog === "grade"}
            onOpenChange={(open) => setDialog(open ? "grade" : null)}
            nextLevelOrder={nextLevelOrder}
          />
          <NewSectionDialog
            open={dialog === "section"}
            onOpenChange={(open) => setDialog(open ? "section" : null)}
            terms={data.terms}
            grades={data.grades}
            defaultTermId={defaultSectionTerm}
            defaultGradeId={sectionGradeId}
          />
        </>
      )}
    </div>
  );
}
function TargetDialogs({
  target: { item, action },
  isAdmin,
  onClose,
}: {
  target: ActionTarget;
  isAdmin: boolean;
  onClose: () => void;
}) {
  const dialogProps = (a: ItemAction) => ({
    open: action === a,
    onOpenChange: (open: boolean) => {
      if (!open) onClose();
    },
  });

  return (
    <>
      <ViewDetailsDialog {...dialogProps("view")} target={item} />
      {isAdmin &&
        (item.type === "grade" ? (
          <>
            <EditGradeDialog {...dialogProps("edit")} grade={item.grade} />
            <DeleteGradeDialog {...dialogProps("delete")} grade={item.grade} />
          </>
        ) : (
          <>
            <EditSectionDialog
              {...dialogProps("edit")}
              section={item.section}
            />
            <DeleteSectionDialog
              {...dialogProps("delete")}
              section={item.section}
            />
          </>
        ))}
    </>
  );
}
