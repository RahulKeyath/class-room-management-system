import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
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
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button, buttonVariants } from "@/components/ui/button";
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
import { Progress } from "@/components/ui/progress";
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
  api,
  apiErrorMessage,
  type AcademicTerm,
  type AcademicTermStatus,
  type Grade,
  type GradeOverview,
  type Section,
  type Teacher,
} from "@/lib/api";
import { cn, initials } from "@/lib/utils";

// Radix Select reserves the empty string, so "no teacher" needs its own value
const NO_TEACHER = "none";

export function CapacityBar({
  enrolled,
  capacity,
}: {
  enrolled: number;
  capacity: number;
}) {
  const percent = Math.min(100, Math.round((enrolled / capacity) * 100));
  const isFull = enrolled >= capacity;

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between text-xs text-muted-foreground">
        <span>{isFull ? "At capacity" : "Enrolled"}</span>
        <span className="font-medium text-foreground tabular-nums">
          {enrolled}/{capacity}
        </span>
      </div>
      <Progress
        value={percent}
        aria-label={`${enrolled} of ${capacity} seats filled`}
        className={cn(
          "h-1.5",
          isFull && "bg-destructive/20 [&>div]:bg-destructive",
        )}
      />
    </div>
  );
}

interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function Field({
  id,
  label,
  children,
}: {
  id: string;
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="space-y-1.5 min-w-0">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  );
}

function FormDialog({
  open,
  onOpenChange,
  title,
  description,
  submitLabel,
  isPending,
  canSubmit = true,
  onSubmit,
  children,
}: DialogProps & {
  title: string;
  description: string;
  submitLabel: string;
  isPending: boolean;
  canSubmit?: boolean;
  onSubmit: () => void;
  children: ReactNode;
}) {
  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    onSubmit();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>{description}</DialogDescription>
          </DialogHeader>
          {children}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={isPending || !canSubmit}>
              {isPending ? "Saving…" : submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// Shared success/error handling: refresh the page data, confirm, close.
function useAcademicMutation<P, R>(
  mutationFn: (payload: P) => Promise<R>,
  successTitle: string,
  errorTitle: string,
  onDone: () => void,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ["academics"] });
      toast.success(successTitle);
      onDone();
    },
    onError: (err) => {
      toast.error(errorTitle, { description: apiErrorMessage(err) });
    },
  });
}

const EMPTY_TERM = {
  name: "",
  code: "",
  start_date: "",
  end_date: "",
  status: "upcoming" as AcademicTermStatus,
  is_current: false,
};

export function NewTermDialog({ open, onOpenChange }: DialogProps) {
  const [form, setForm] = useState(EMPTY_TERM);
  const mutation = useAcademicMutation(
    api.createAcademicTerm,
    "Academic term created",
    "Could not create term",
    () => onOpenChange(false),
  );

  useEffect(() => {
    if (open) setForm(EMPTY_TERM);
  }, [open]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New academic term"
      description="Terms group your sections by academic year or semester."
      submitLabel="Create term"
      isPending={mutation.isPending}
      onSubmit={() => mutation.mutate(form)}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="term-name" label="Name">
          <Input
            id="term-name"
            required
            maxLength={100}
            placeholder="2027-2028 Academic Year"
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
        </Field>
        <Field id="term-code" label="Code">
          <Input
            id="term-code"
            required
            maxLength={50}
            placeholder="AY-2027-28"
            value={form.code}
            onChange={(e) => setForm({ ...form, code: e.target.value })}
          />
        </Field>
        <Field id="term-start" label="Start date">
          <Input
            id="term-start"
            type="date"
            required
            value={form.start_date}
            onChange={(e) => setForm({ ...form, start_date: e.target.value })}
          />
        </Field>
        <Field id="term-end" label="End date">
          <Input
            id="term-end"
            type="date"
            required
            min={form.start_date || undefined}
            value={form.end_date}
            onChange={(e) => setForm({ ...form, end_date: e.target.value })}
          />
        </Field>
        <Field id="term-status" label="Status">
          <Select
            value={form.is_current ? "active" : form.status}
            disabled={form.is_current}
            onValueChange={(status) =>
              setForm({ ...form, status: status as AcademicTermStatus })
            }
          >
            <SelectTrigger id="term-status">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="upcoming">Upcoming</SelectItem>
              <SelectItem value="active">Active</SelectItem>
              <SelectItem value="archived">Archived</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <div className="flex items-end pb-2">
          <div className="flex items-center gap-2">
            <Switch
              id="term-current"
              checked={form.is_current}
              onCheckedChange={(is_current) => setForm({ ...form, is_current })}
            />
            <Label htmlFor="term-current">Make current term</Label>
          </div>
        </div>
      </div>
    </FormDialog>
  );
}

const EMPTY_GRADE = {
  name: "",
  code: "",
  level_order: "",
  curriculum: "General",
  description: "",
};

export function NewGradeDialog({
  open,
  onOpenChange,
  nextLevelOrder,
}: DialogProps & { nextLevelOrder: number }) {
  const [form, setForm] = useState(EMPTY_GRADE);
  const mutation = useAcademicMutation(
    api.createGrade,
    "Grade level created",
    "Could not create grade",
    () => onOpenChange(false),
  );

  useEffect(() => {
    if (open) setForm({ ...EMPTY_GRADE, level_order: String(nextLevelOrder) });
  }, [open, nextLevelOrder]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New grade level"
      description="Grades are the standards or year levels your sections belong to."
      submitLabel="Create grade"
      isPending={mutation.isPending}
      onSubmit={() =>
        mutation.mutate({ ...form, level_order: Number(form.level_order) })
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="grade-name" label="Name">
          <Input
            id="grade-name"
            required
            maxLength={100}
            placeholder="Grade 13"
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
        </Field>
        <Field id="grade-code" label="Code">
          <Input
            id="grade-code"
            required
            maxLength={50}
            placeholder="G13"
            value={form.code}
            onChange={(e) => setForm({ ...form, code: e.target.value })}
          />
        </Field>
        <Field id="grade-order" label="Level order">
          <Input
            id="grade-order"
            type="number"
            required
            min={1}
            value={form.level_order}
            onChange={(e) => setForm({ ...form, level_order: e.target.value })}
          />
        </Field>
        <Field id="grade-curriculum" label="Curriculum">
          <Input
            id="grade-curriculum"
            maxLength={100}
            value={form.curriculum}
            onChange={(e) => setForm({ ...form, curriculum: e.target.value })}
          />
        </Field>
      </div>
      <Field id="grade-description" label="Description">
        <Textarea
          id="grade-description"
          rows={2}
          value={form.description}
          onChange={(e) => setForm({ ...form, description: e.target.value })}
        />
      </Field>
    </FormDialog>
  );
}

const EMPTY_SECTION = {
  term: "",
  grade: "",
  section_name: "",
  room_number: "",
  capacity: "40",
  teacher: NO_TEACHER,
};

export function NewSectionDialog({
  open,
  onOpenChange,
  terms,
  grades,
  defaultTermId,
  defaultGradeId,
}: DialogProps & {
  terms: AcademicTerm[];
  grades: Grade[];
  defaultTermId?: number;
  defaultGradeId?: number;
}) {
  const [form, setForm] = useState(EMPTY_SECTION);
  const openTerms = terms.filter((t) => t.status !== "archived");
  const mutation = useAcademicMutation(
    api.createSection,
    "Section created",
    "Could not create section",
    () => onOpenChange(false),
  );
  const { data: teachers = [] } = useQuery({
    queryKey: ["academics", "teachers"],
    queryFn: api.getTeachers,
    enabled: open,
  });

  useEffect(() => {
    if (open) {
      setForm({
        ...EMPTY_SECTION,
        term: defaultTermId ? String(defaultTermId) : "",
        grade: defaultGradeId ? String(defaultGradeId) : "",
      });
    }
  }, [open, defaultTermId, defaultGradeId]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title="New class section"
      description="A section is a cohort of students within a grade for one term."
      submitLabel="Create section"
      isPending={mutation.isPending}
      canSubmit={Boolean(form.term && form.grade)}
      onSubmit={() =>
        mutation.mutate({
          academic_term_id: Number(form.term),
          grade_id: Number(form.grade),
          section_name: form.section_name,
          room_number: form.room_number,
          capacity: Number(form.capacity),
          teacher_id: form.teacher === NO_TEACHER ? null : Number(form.teacher),
        })
      }
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="section-term" label="Academic term">
          <Select
            value={form.term}
            onValueChange={(term) => setForm({ ...form, term })}
          >
            <SelectTrigger id="section-term">
              <SelectValue placeholder="Select a term" />
            </SelectTrigger>
            <SelectContent>
              {openTerms.map((term) => (
                <SelectItem key={term.id} value={String(term.id)}>
                  {term.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field id="section-grade" label="Grade">
          <Select
            value={form.grade}
            onValueChange={(grade) => setForm({ ...form, grade })}
          >
            <SelectTrigger id="section-grade">
              <SelectValue placeholder="Select a grade" />
            </SelectTrigger>
            <SelectContent>
              {grades.map((grade) => (
                <SelectItem key={grade.id} value={String(grade.id)}>
                  {grade.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field id="section-name" label="Section">
          <Input
            id="section-name"
            required
            maxLength={50}
            placeholder="A"
            value={form.section_name}
            onChange={(e) => setForm({ ...form, section_name: e.target.value })}
          />
        </Field>
        <Field id="section-room" label="Room">
          <Input
            id="section-room"
            maxLength={50}
            placeholder="402"
            value={form.room_number}
            onChange={(e) => setForm({ ...form, room_number: e.target.value })}
          />
        </Field>
        <Field id="section-capacity" label="Capacity">
          <Input
            id="section-capacity"
            type="number"
            required
            min={1}
            value={form.capacity}
            onChange={(e) => setForm({ ...form, capacity: e.target.value })}
          />
        </Field>
        <Field id="section-teacher" label="Class teacher">
          <Select
            value={form.teacher}
            onValueChange={(teacher) => setForm({ ...form, teacher })}
          >
            <SelectTrigger id="section-teacher">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NO_TEACHER}>Unassigned</SelectItem>
              {teachers.map((teacher) => (
                <SelectItem key={teacher.id} value={String(teacher.id)}>
                  {teacher.full_name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      </div>
    </FormDialog>
  );
}

function gradeForm(grade: Grade) {
  return {
    name: grade.name,
    code: grade.code,
    level_order: String(grade.level_order),
    curriculum: grade.curriculum,
    description: grade.description,
  };
}

export function EditGradeDialog({
  open,
  onOpenChange,
  grade,
}: DialogProps & { grade: Grade }) {
  const [form, setForm] = useState(() => gradeForm(grade));
  const mutation = useAcademicMutation(
    (payload: typeof form) =>
      api.updateGrade(grade.id, {
        ...payload,
        level_order: Number(payload.level_order),
      }),
    "Grade level updated",
    "Could not update grade",
    () => onOpenChange(false),
  );

  useEffect(() => {
    if (open) setForm(gradeForm(grade));
  }, [open, grade]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Edit ${grade.name}`}
      description="Changes apply to this grade in every academic term."
      submitLabel="Save changes"
      isPending={mutation.isPending}
      onSubmit={() => mutation.mutate(form)}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="edit-grade-name" label="Name">
          <Input
            id="edit-grade-name"
            required
            maxLength={100}
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
          />
        </Field>
        <Field id="edit-grade-code" label="Code">
          <Input
            id="edit-grade-code"
            required
            maxLength={50}
            value={form.code}
            onChange={(e) => setForm({ ...form, code: e.target.value })}
          />
        </Field>
        <Field id="edit-grade-order" label="Level order">
          <Input
            id="edit-grade-order"
            type="number"
            required
            min={1}
            value={form.level_order}
            onChange={(e) => setForm({ ...form, level_order: e.target.value })}
          />
        </Field>
        <Field id="edit-grade-curriculum" label="Curriculum">
          <Input
            id="edit-grade-curriculum"
            maxLength={100}
            value={form.curriculum}
            onChange={(e) => setForm({ ...form, curriculum: e.target.value })}
          />
        </Field>
      </div>
      <Field id="edit-grade-description" label="Description">
        <Textarea
          id="edit-grade-description"
          rows={2}
          value={form.description}
          onChange={(e) => setForm({ ...form, description: e.target.value })}
        />
      </Field>
    </FormDialog>
  );
}

function sectionForm(section: Section) {
  return {
    section_name: section.section_name,
    room_number: section.room_number,
    capacity: String(section.capacity),
    teacher:
      section.teacher_id === null ? NO_TEACHER : String(section.teacher_id),
    status: section.status,
  };
}

export function EditSectionDialog({
  open,
  onOpenChange,
  section,
}: DialogProps & { section: Section }) {
  const [form, setForm] = useState(() => sectionForm(section));
  const mutation = useAcademicMutation(
    (payload: typeof form) =>
      api.updateSection(section.id, {
        section_name: payload.section_name,
        room_number: payload.room_number,
        capacity: Number(payload.capacity),
        teacher_id:
          payload.teacher === NO_TEACHER ? null : Number(payload.teacher),
        status: payload.status,
      }),
    "Section updated",
    "Could not update section",
    () => onOpenChange(false),
  );
  const { data: activeTeachers = [] } = useQuery({
    queryKey: ["academics", "teachers"],
    queryFn: api.getTeachers,
    enabled: open,
  });

  // Keep a class teacher who is no longer active selectable, so saving other
  // changes does not silently unassign them
  const teachers: Teacher[] = [...activeTeachers];
  if (
    section.teacher_id !== null &&
    !teachers.some((t) => t.id === section.teacher_id)
  ) {
    teachers.unshift({
      id: section.teacher_id,
      full_name: section.teacher_name ?? `Teacher #${section.teacher_id}`,
      email: section.teacher_email ?? "",
      title: "",
    });
  }

  useEffect(() => {
    if (open) setForm(sectionForm(section));
  }, [open, section]);

  return (
    <FormDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Edit ${section.grade_name} · Section ${section.section_name}`}
      description="Update the room, capacity, class teacher or status of this section."
      submitLabel="Save changes"
      isPending={mutation.isPending}
      onSubmit={() => mutation.mutate(form)}
    >
      <div className="grid gap-4 sm:grid-cols-2">
        <Field id="edit-section-name" label="Section">
          <Input
            id="edit-section-name"
            required
            maxLength={50}
            value={form.section_name}
            onChange={(e) => setForm({ ...form, section_name: e.target.value })}
          />
        </Field>
        <Field id="edit-section-room" label="Room">
          <Input
            id="edit-section-room"
            maxLength={50}
            value={form.room_number}
            onChange={(e) => setForm({ ...form, room_number: e.target.value })}
          />
        </Field>
        <Field id="edit-section-capacity" label="Capacity">
          <Input
            id="edit-section-capacity"
            type="number"
            required
            min={1}
            value={form.capacity}
            onChange={(e) => setForm({ ...form, capacity: e.target.value })}
          />
        </Field>
        <Field id="edit-section-status" label="Status">
          <Select
            value={form.status}
            onValueChange={(status) =>
              setForm({ ...form, status: status as Section["status"] })
            }
          >
            <SelectTrigger id="edit-section-status">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="active">Active</SelectItem>
              <SelectItem value="archived">Archived</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <div className="sm:col-span-2">
          <Field id="edit-section-teacher" label="Class teacher">
            <Select
              value={form.teacher}
              onValueChange={(teacher) => setForm({ ...form, teacher })}
            >
              <SelectTrigger id="edit-section-teacher">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NO_TEACHER}>Unassigned</SelectItem>
                {teachers.map((teacher) => (
                  <SelectItem key={teacher.id} value={String(teacher.id)}>
                    {teacher.full_name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        </div>
      </div>
    </FormDialog>
  );
}

function ConfirmDeleteDialog({
  open,
  onOpenChange,
  title,
  description,
  warning,
  confirmLabel,
  isPending,
  onConfirm,
}: DialogProps & {
  title: string;
  description: string;
  warning?: string;
  confirmLabel: string;
  isPending: boolean;
  onConfirm: () => void;
}) {
  return (
    <AlertDialog open={open} onOpenChange={onOpenChange}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        {warning && (
          <p className="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-sm text-destructive">
            {warning}
          </p>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={isPending}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            className={buttonVariants({ variant: "destructive" })}
            disabled={isPending}
            onClick={(e) => {
              // Stay open until the request settles; success closes it
              e.preventDefault();
              onConfirm();
            }}
          >
            {isPending ? "Deleting…" : confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

function plural(count: number, noun: string) {
  return `${count} ${noun}${count === 1 ? "" : "s"}`;
}

export function DeleteGradeDialog({
  open,
  onOpenChange,
  grade,
}: DialogProps & { grade: GradeOverview }) {
  const mutation = useAcademicMutation(
    () => api.deleteGrade(grade.id, true),
    `${grade.name} deleted`,
    "Could not delete grade",
    () => onOpenChange(false),
  );
  const count = grade.sections.length;

  return (
    <ConfirmDeleteDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Delete ${grade.name}?`}
      description="This permanently removes the grade level, along with its sections in every term and their enrolments. This cannot be undone."
      warning={
        count > 0
          ? `This grade has ${plural(count, "section")} in this term. Deleting will remove them.`
          : undefined
      }
      confirmLabel="Delete grade"
      isPending={mutation.isPending}
      onConfirm={() => mutation.mutate(undefined)}
    />
  );
}

export function DeleteSectionDialog({
  open,
  onOpenChange,
  section,
}: DialogProps & { section: Section }) {
  const mutation = useAcademicMutation(
    () => api.deleteSection(section.id, true),
    `Section ${section.section_name} deleted`,
    "Could not delete section",
    () => onOpenChange(false),
  );
  const enrolled = section.enrolled_count;

  return (
    <ConfirmDeleteDialog
      open={open}
      onOpenChange={onOpenChange}
      title={`Delete ${section.grade_name} · Section ${section.section_name}?`}
      description="This permanently removes the section and its attendance history. This cannot be undone."
      warning={
        enrolled > 0
          ? `This section has ${plural(enrolled, "enrolled student")}. Deleting will unenrol them.`
          : undefined
      }
      confirmLabel="Delete section"
      isPending={mutation.isPending}
      onConfirm={() => mutation.mutate(undefined)}
    />
  );
}

function DetailRow({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  return (
    <div className="flex items-start justify-between gap-4 py-2 text-sm">
      <dt className="text-muted-foreground shrink-0">{label}</dt>
      <dd className="text-foreground font-medium text-right min-w-0 break-words">
        {children}
      </dd>
    </div>
  );
}

export type DetailsTarget =
  | { type: "grade"; grade: GradeOverview }
  | { type: "section"; section: Section };

export function ViewDetailsDialog({
  open,
  onOpenChange,
  target,
}: DialogProps & { target: DetailsTarget }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {target.type === "grade" ? (
          <GradeDetails grade={target.grade} />
        ) : (
          <SectionDetails section={target.section} />
        )}
      </DialogContent>
    </Dialog>
  );
}

function GradeDetails({ grade }: { grade: GradeOverview }) {
  const enrolled = grade.sections.reduce((n, s) => n + s.enrolled_count, 0);
  const capacity = grade.sections.reduce((n, s) => n + s.capacity, 0);

  return (
    <>
      <DialogHeader>
        <DialogTitle>{grade.name}</DialogTitle>
        <DialogDescription>
          {grade.description || "Grade level details"}
        </DialogDescription>
      </DialogHeader>
      <dl className="divide-y divide-border/70">
        <DetailRow label="Code">
          <Badge variant="outline" className="font-mono">
            {grade.code}
          </Badge>
        </DetailRow>
        <DetailRow label="Level order">{grade.level_order}</DetailRow>
        <DetailRow label="Curriculum">{grade.curriculum}</DetailRow>
        <DetailRow label="Sections this term">
          {grade.sections.length}
        </DetailRow>
        <DetailRow label="Grade ID">
          <span className="font-mono text-muted-foreground">#{grade.id}</span>
        </DetailRow>
      </dl>
      {capacity > 0 && <CapacityBar enrolled={enrolled} capacity={capacity} />}
    </>
  );
}

function SectionDetails({ section }: { section: Section }) {
  return (
    <>
      <DialogHeader>
        <DialogTitle>
          {section.grade_name} · Section {section.section_name}
        </DialogTitle>
        <DialogDescription>{section.name}</DialogDescription>
      </DialogHeader>
      <dl className="divide-y divide-border/70">
        <DetailRow label="Status">
          <Badge
            variant={section.status === "active" ? "default" : "secondary"}
          >
            {section.status === "active" ? "Active" : "Archived"}
          </Badge>
        </DetailRow>
        <DetailRow label="Grade code">
          <Badge variant="outline" className="font-mono">
            {section.grade_code}
          </Badge>
        </DetailRow>
        <DetailRow label="Room">{section.room_number || "—"}</DetailRow>
        <DetailRow label="Section ID">
          <span className="font-mono text-muted-foreground">#{section.id}</span>
        </DetailRow>
      </dl>
      <CapacityBar
        enrolled={section.enrolled_count}
        capacity={section.capacity}
      />
      <div className="rounded-xl border border-border/70 p-3">
        <p className="text-xs font-semibold text-muted-foreground uppercase tracking-wider mb-2">
          Class teacher
        </p>
        {section.teacher_name ? (
          <div className="flex items-center gap-3 min-w-0">
            <Avatar className="h-9 w-9 shrink-0">
              <AvatarFallback className="text-xs font-semibold">
                {initials(section.teacher_name)}
              </AvatarFallback>
            </Avatar>
            <div className="min-w-0">
              <p className="text-sm font-medium text-foreground truncate">
                {section.teacher_name}
              </p>
              {section.teacher_email && (
                <p className="text-xs text-muted-foreground truncate">
                  {section.teacher_email}
                </p>
              )}
            </div>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground italic">
            No class teacher assigned
          </p>
        )}
      </div>
    </>
  );
}
