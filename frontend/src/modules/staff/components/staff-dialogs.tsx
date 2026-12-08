import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BookOpen, Plus } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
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
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type EmploymentType,
  type StaffProfile,
  type StaffRole,
  type StaffStatus,
  type UpdateStaffPayload,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  EMPLOYMENT_LABELS,
  STATUS_LABELS,
  useDepartments,
  useRoleOptions,
} from "../lib";

// Radix Select reserves the empty string, so "not set" needs its own value
const NONE = "none";

interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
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

function FormSection({
  step,
  title,
  description,
  children,
}: {
  step: number;
  title: string;
  description: string;
  children: ReactNode;
}) {
  return (
    <section className="space-y-3">
      <div className="flex items-start gap-2.5 min-w-0">
        <span className="h-6 w-6 shrink-0 rounded-full bg-primary/10 text-primary text-xs font-semibold flex items-center justify-center">
          {step}
        </span>
        <div className="min-w-0">
          <h3 className="text-sm font-semibold text-foreground">{title}</h3>
          <p className="text-xs text-muted-foreground">{description}</p>
        </div>
      </div>
      {children}
    </section>
  );
}

interface StaffForm {
  full_name: string;
  email: string;
  role: StaffRole;
  employee_id: string;
  designation: string;
  department: string;
  qualification: string;
  specialization: string;
  joining_date: string;
  employment_type: EmploymentType;
  status: StaffStatus;
  phone: string;
  emergency_contact: string;
  address: string;
}

const EMPTY_STAFF: StaffForm = {
  full_name: "",
  email: "",
  role: "teacher",
  employee_id: "",
  designation: "",
  department: NONE,
  qualification: "",
  specialization: "",
  joining_date: "",
  employment_type: "full_time",
  status: "active",
  phone: "",
  emergency_contact: "",
  address: "",
};

function formFromProfile(staff: StaffProfile): StaffForm {
  return {
    full_name: staff.full_name,
    email: staff.email,
    role: staff.role,
    employee_id: staff.employee_id,
    designation: staff.designation,
    department: staff.department_id ? String(staff.department_id) : NONE,
    qualification: staff.qualification,
    specialization: staff.specialization,
    joining_date: staff.joining_date,
    employment_type: staff.employment_type,
    status: staff.status,
    phone: staff.phone,
    emergency_contact: staff.emergency_contact,
    address: staff.address,
  };
}

function toPayload(form: StaffForm): UpdateStaffPayload {
  return {
    full_name: form.full_name,
    employee_id: form.employee_id,
    designation: form.designation,
    department_id: form.department === NONE ? null : Number(form.department),
    qualification: form.qualification,
    specialization: form.specialization,
    joining_date: form.joining_date || undefined,
    employment_type: form.employment_type,
    status: form.status,
    phone: form.phone,
    emergency_contact: form.emergency_contact,
    address: form.address,
  };
}

// Shared success/error handling: refresh staff and the catalog's counts, confirm, close.
function useStaffMutation<P, R>(
  mutationFn: (payload: P) => Promise<R>,
  successTitle: (result: R) => string,
  errorTitle: string,
  onDone: (result: R) => void,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: async (result) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["staff"] }),
        queryClient.invalidateQueries({ queryKey: ["courses"] }),
      ]);
      toast.success(successTitle(result));
      onDone(result);
    },
    onError: (err) => {
      toast.error(errorTitle, { description: apiErrorMessage(err) });
    },
  });
}

/**
 * Onboards a staff member, or edits one when `staff` is given. Editing keeps
 * the sign-in email; a new role moves the account to it (signing it out).
 */
export function StaffFormDialog({
  open,
  onOpenChange,
  staff,
  onSaved,
}: DialogProps & {
  staff?: StaffProfile;
  onSaved?: (staff: StaffProfile) => void;
}) {
  const isEdit = Boolean(staff);
  const [form, setForm] = useState(EMPTY_STAFF);
  const departments = useDepartments();
  // Any active role of the institution but the learner ones; those
  // administering access only for an account that may hand them out
  const roleOptions = useRoleOptions(open);
  const currentRole = roleOptions.options.find((r) => r.slug === staff?.role);
  // A role the account may not take away stays as it is
  const roleLocked =
    isEdit && currentRole !== undefined && !currentRole.assignable;

  const done = (saved: StaffProfile) => {
    onOpenChange(false);
    onSaved?.(saved);
  };
  const create = useStaffMutation(
    api.createStaff,
    (s) => `${s.full_name} onboarded`,
    "Could not onboard staff member",
    done,
  );
  const update = useStaffMutation(
    (payload: UpdateStaffPayload) => api.updateStaff(staff!.id, payload),
    (s) => `${s.full_name} updated`,
    "Could not update staff member",
    done,
  );
  const mutation = isEdit ? update : create;

  useEffect(() => {
    if (open) setForm(staff ? formFromProfile(staff) : EMPTY_STAFF);
  }, [open, staff]);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const payload = toPayload(form);
    if (isEdit) {
      // A new role signs the account out everywhere; the same one is not sent
      update.mutate(
        form.role !== staff!.role ? { ...payload, role: form.role } : payload,
      );
      return;
    }
    create.mutate({ ...payload, email: form.email, role: form.role });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl max-h-[90vh] overflow-y-auto">
        <form onSubmit={handleSubmit} className="space-y-6">
          <DialogHeader>
            <DialogTitle>
              {isEdit ? `Edit ${staff!.full_name}` : "Add faculty / staff"}
            </DialogTitle>
            <DialogDescription>
              {isEdit
                ? "Update the employee record and employment details."
                : "Creates the sign-in account and employee profile. An existing account with this email and role is linked instead."}
            </DialogDescription>
          </DialogHeader>

          <FormSection
            step={1}
            title="Identity & account"
            description="Who they are and how they sign in."
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="staff-name" label="Full name">
                <Input
                  id="staff-name"
                  required
                  maxLength={150}
                  placeholder="Ms. Ritu Menon"
                  value={form.full_name}
                  onChange={(e) =>
                    setForm({ ...form, full_name: e.target.value })
                  }
                />
              </Field>
              <Field
                id="staff-email"
                label="Email"
                hint={
                  isEdit
                    ? "The sign-in email cannot be changed here."
                    : undefined
                }
              >
                <Input
                  id="staff-email"
                  type="email"
                  required
                  disabled={isEdit}
                  maxLength={255}
                  placeholder="r.menon@school.edu"
                  value={form.email}
                  onChange={(e) => setForm({ ...form, email: e.target.value })}
                />
              </Field>
              <Field
                id="staff-role"
                label="Account role"
                hint={
                  roleLocked
                    ? "This role administers access; only someone who manages roles can change it."
                    : isEdit && form.role !== staff!.role
                      ? "Changing the role signs this person out everywhere."
                      : "The role decides what this person can open and do."
                }
              >
                <Select
                  value={form.role}
                  disabled={roleLocked || roleOptions.isLoading}
                  onValueChange={(role) =>
                    setForm({ ...form, role: role as StaffRole })
                  }
                >
                  <SelectTrigger id="staff-role">
                    <SelectValue
                      placeholder={
                        roleOptions.isLoading
                          ? "Loading roles…"
                          : "Choose a role"
                      }
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {roleOptions.options.map((r) => (
                      <SelectItem
                        key={r.slug}
                        value={r.slug}
                        disabled={!r.assignable}
                      >
                        {r.name}
                        {r.assignable ? "" : " · needs role management"}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field id="staff-employee-id" label="Employee ID">
                <Input
                  id="staff-employee-id"
                  required
                  maxLength={50}
                  placeholder="EMP-T-0042"
                  value={form.employee_id}
                  onChange={(e) =>
                    setForm({ ...form, employee_id: e.target.value })
                  }
                />
              </Field>
            </div>
          </FormSection>

          <FormSection
            step={2}
            title="Employment"
            description="Role in the institution and contract terms."
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="staff-designation" label="Designation">
                <Input
                  id="staff-designation"
                  maxLength={100}
                  placeholder="Faculty Member"
                  value={form.designation}
                  onChange={(e) =>
                    setForm({ ...form, designation: e.target.value })
                  }
                />
              </Field>
              <Field id="staff-department" label="Department">
                <Select
                  value={form.department}
                  onValueChange={(department) =>
                    setForm({ ...form, department })
                  }
                >
                  <SelectTrigger id="staff-department">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Not assigned</SelectItem>
                    {departments.map((d) => (
                      <SelectItem key={d.id} value={String(d.id)}>
                        {d.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field id="staff-employment" label="Employment type">
                <Select
                  value={form.employment_type}
                  onValueChange={(type) =>
                    setForm({
                      ...form,
                      employment_type: type as EmploymentType,
                    })
                  }
                >
                  <SelectTrigger id="staff-employment">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {Object.entries(EMPLOYMENT_LABELS).map(([key, label]) => (
                      <SelectItem key={key} value={key}>
                        {label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field
                id="staff-joining"
                label="Joining date"
                hint={isEdit ? undefined : "Defaults to today."}
              >
                <Input
                  id="staff-joining"
                  type="date"
                  value={form.joining_date}
                  onChange={(e) =>
                    setForm({ ...form, joining_date: e.target.value })
                  }
                />
              </Field>
              <Field id="staff-qualification" label="Qualification">
                <Input
                  id="staff-qualification"
                  maxLength={255}
                  placeholder="M.Sc. Physics, B.Ed."
                  value={form.qualification}
                  onChange={(e) =>
                    setForm({ ...form, qualification: e.target.value })
                  }
                />
              </Field>
              <Field id="staff-specialization" label="Specialization">
                <Input
                  id="staff-specialization"
                  maxLength={255}
                  placeholder="Optional"
                  value={form.specialization}
                  onChange={(e) =>
                    setForm({ ...form, specialization: e.target.value })
                  }
                />
              </Field>
              {isEdit && (
                <Field id="staff-status" label="Status">
                  <Select
                    value={form.status}
                    onValueChange={(status) =>
                      setForm({ ...form, status: status as StaffStatus })
                    }
                  >
                    <SelectTrigger id="staff-status">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {Object.entries(STATUS_LABELS).map(([key, label]) => (
                        <SelectItem key={key} value={key}>
                          {label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              )}
            </div>
          </FormSection>

          <FormSection
            step={3}
            title="Contact"
            description="How to reach them, and whom to call in an emergency."
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="staff-phone" label="Phone">
                <Input
                  id="staff-phone"
                  type="tel"
                  maxLength={50}
                  placeholder="+91 98765 43210"
                  value={form.phone}
                  onChange={(e) => setForm({ ...form, phone: e.target.value })}
                />
              </Field>
              <Field id="staff-emergency" label="Emergency contact">
                <Input
                  id="staff-emergency"
                  type="tel"
                  maxLength={50}
                  placeholder="Optional"
                  value={form.emergency_contact}
                  onChange={(e) =>
                    setForm({ ...form, emergency_contact: e.target.value })
                  }
                />
              </Field>
              <div className="sm:col-span-2">
                <Field id="staff-address" label="Address">
                  <Textarea
                    id="staff-address"
                    rows={2}
                    maxLength={500}
                    placeholder="Optional"
                    value={form.address}
                    onChange={(e) =>
                      setForm({ ...form, address: e.target.value })
                    }
                  />
                </Field>
              </div>
            </div>
          </FormSection>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={mutation.isPending}>
              {mutation.isPending
                ? "Saving…"
                : isEdit
                  ? "Save changes"
                  : "Add to directory"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Assigns a subject to a teacher for one section of a term. */
export function AssignCourseDialog({
  open,
  onOpenChange,
  staff,
}: DialogProps & { staff: StaffProfile }) {
  const { user } = useAuth();
  const institution = user.institution_id;
  const [termId, setTermId] = useState(NONE);
  const [courseId, setCourseId] = useState(NONE);
  const [sectionId, setSectionId] = useState(NONE);
  const [periods, setPeriods] = useState("4");

  const terms = useQuery({
    queryKey: ["academics", "terms", institution],
    queryFn: api.getAcademicTerms,
    enabled: open,
  });
  const courses = useQuery({
    queryKey: ["courses", institution],
    queryFn: api.getCourses,
    enabled: open,
  });
  const sections = useQuery({
    queryKey: ["academics", "sections", institution, Number(termId)],
    queryFn: () => api.getSections(Number(termId)),
    enabled: open && termId !== NONE,
  });

  const openTerms = (terms.data ?? []).filter((t) => t.status !== "archived");
  const activeCourses = (courses.data ?? []).filter(
    (c) => c.status === "active",
  );
  const activeSections = (sections.data ?? []).filter(
    (s) => s.status === "active",
  );

  useEffect(() => {
    if (!open) return;
    setCourseId(NONE);
    setSectionId(NONE);
    setPeriods("4");
  }, [open]);

  // Start from the current term once the terms arrive
  const currentTermId = terms.data?.find((t) => t.is_current)?.id;
  useEffect(() => {
    if (open) setTermId(currentTermId ? String(currentTermId) : NONE);
  }, [open, currentTermId]);

  const mutation = useStaffMutation(
    () =>
      api.assignCourseToTeacher(staff.id, {
        course_id: Number(courseId),
        section_id: Number(sectionId),
        academic_term_id: Number(termId),
        periods_per_week: Number(periods),
      }),
    (a) =>
      `${a.course_name} assigned for ${a.grade_name} • Section ${a.section_name}`,
    "Could not assign subject",
    () => onOpenChange(false),
  );

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    mutation.mutate(undefined);
  };

  const ready = termId !== NONE && courseId !== NONE && sectionId !== NONE;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>Assign a subject</DialogTitle>
            <DialogDescription>
              {staff.full_name} will teach the subject to the chosen section.
              Each subject has one teacher per section and term.
            </DialogDescription>
          </DialogHeader>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="sm:col-span-2">
              <Field id="assign-course" label="Subject">
                <Select value={courseId} onValueChange={setCourseId}>
                  <SelectTrigger id="assign-course">
                    <SelectValue placeholder="Choose a subject" />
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
            </div>
            <Field id="assign-term" label="Academic term">
              <Select
                value={termId}
                onValueChange={(v) => {
                  setTermId(v);
                  setSectionId(NONE);
                }}
              >
                <SelectTrigger id="assign-term">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE} disabled>
                    {openTerms.length > 0 ? "Choose a term" : "No open terms"}
                  </SelectItem>
                  {openTerms.map((t) => (
                    <SelectItem key={t.id} value={String(t.id)}>
                      {t.name}
                      {t.is_current ? " (current)" : ""}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field id="assign-section" label="Section">
              <Select
                value={sectionId}
                disabled={termId === NONE}
                onValueChange={setSectionId}
              >
                <SelectTrigger id="assign-section">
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
            <Field
              id="assign-periods"
              label="Periods per week"
              hint="Between 1 and 30."
            >
              <Input
                id="assign-periods"
                type="number"
                required
                min={1}
                max={30}
                value={periods}
                onChange={(e) => setPeriods(e.target.value)}
              />
            </Field>
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={!ready || mutation.isPending}>
              {mutation.isPending ? "Assigning…" : "Assign subject"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

interface CourseForm {
  name: string;
  code: string;
  department: string;
  credits: string;
  description: string;
}

const EMPTY_COURSE: CourseForm = {
  name: "",
  code: "",
  department: NONE,
  credits: "1",
  description: "",
};

/** Lists the institution's subjects; administrators can add new ones. */
export function CourseCatalogDialog({
  open,
  onOpenChange,
  canEdit,
}: DialogProps & { canEdit: boolean }) {
  const { user } = useAuth();
  const [form, setForm] = useState(EMPTY_COURSE);
  const departments = useDepartments();

  const courses = useQuery({
    queryKey: ["courses", user.institution_id],
    queryFn: api.getCourses,
    enabled: open,
  });
  const create = useStaffMutation(
    () =>
      api.createCourse({
        name: form.name,
        code: form.code,
        department_id:
          form.department === NONE ? null : Number(form.department),
        credits: Number(form.credits),
        description: form.description,
      }),
    (c) => `${c.name} added to the catalog`,
    "Could not add subject",
    () => setForm(EMPTY_COURSE),
  );

  useEffect(() => {
    if (open) setForm(EMPTY_COURSE);
  }, [open]);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    create.mutate(undefined);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>Course catalog</DialogTitle>
          <DialogDescription>
            Subjects offered by the institution. Teachers are assigned subjects
            per section from their profile.
          </DialogDescription>
        </DialogHeader>

        {canEdit && (
          <form
            onSubmit={handleSubmit}
            className="rounded-xl border border-border/70 p-3 space-y-3"
          >
            <p className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
              Add a subject
            </p>
            <div className="grid gap-3 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
              <Field id="course-name" label="Name">
                <Input
                  id="course-name"
                  required
                  maxLength={100}
                  placeholder="Biology"
                  value={form.name}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                />
              </Field>
              <Field id="course-code" label="Code">
                <Input
                  id="course-code"
                  required
                  maxLength={50}
                  placeholder="BIO"
                  value={form.code}
                  onChange={(e) => setForm({ ...form, code: e.target.value })}
                />
              </Field>
              <Field id="course-department" label="Department">
                <Select
                  value={form.department}
                  onValueChange={(department) =>
                    setForm({ ...form, department })
                  }
                >
                  <SelectTrigger id="course-department">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Not assigned</SelectItem>
                    {departments.map((d) => (
                      <SelectItem key={d.id} value={String(d.id)}>
                        {d.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field id="course-credits" label="Credits">
                <Input
                  id="course-credits"
                  type="number"
                  required
                  min={0.5}
                  max={20}
                  step={0.5}
                  value={form.credits}
                  onChange={(e) =>
                    setForm({ ...form, credits: e.target.value })
                  }
                />
              </Field>
              <div className="sm:col-span-2">
                <Field id="course-description" label="Description">
                  <Input
                    id="course-description"
                    maxLength={1000}
                    placeholder="Optional"
                    value={form.description}
                    onChange={(e) =>
                      setForm({ ...form, description: e.target.value })
                    }
                  />
                </Field>
              </div>
            </div>
            <div className="flex justify-end">
              <Button type="submit" size="sm" disabled={create.isPending}>
                <Plus className="h-4 w-4" />
                {create.isPending ? "Adding…" : "Add subject"}
              </Button>
            </div>
          </form>
        )}

        <div className="space-y-2">
          {courses.isLoading ? (
            [0, 1, 2].map((i) => (
              <Skeleton key={i} className="h-14 w-full rounded-xl" />
            ))
          ) : courses.isError ? (
            <p className="text-sm text-destructive">
              {apiErrorMessage(courses.error)}
            </p>
          ) : courses.data && courses.data.length > 0 ? (
            courses.data.map((course) => (
              <div
                key={course.id}
                className="flex items-start gap-3 rounded-xl border border-border/70 p-3"
              >
                <div className="h-9 w-9 shrink-0 rounded-lg bg-primary/10 text-primary flex items-center justify-center">
                  <BookOpen className="h-4 w-4" />
                </div>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-sm font-semibold text-foreground">
                      {course.name}
                    </span>
                    <Badge variant="outline" className="font-mono font-normal">
                      {course.code}
                    </Badge>
                    {course.status === "archived" && (
                      <Badge variant="secondary">Archived</Badge>
                    )}
                  </div>
                  <p className="text-xs text-muted-foreground truncate">
                    {[
                      course.department_name,
                      `${course.credits} credit${course.credits === 1 ? "" : "s"}`,
                      course.description,
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                </div>
                <span className="text-xs text-muted-foreground whitespace-nowrap tabular-nums">
                  {course.active_assignments} section
                  {course.active_assignments === 1 ? "" : "s"}
                </span>
              </div>
            ))
          ) : (
            <p className="text-xs text-muted-foreground rounded-xl border border-dashed border-border/70 px-3 py-6 text-center">
              No subjects in the catalog yet
            </p>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
