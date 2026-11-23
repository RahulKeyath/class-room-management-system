import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";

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
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  api,
  apiErrorMessage,
  type EnrollmentStatus,
  type Gender,
  type GuardianPayload,
  type GuardianRelationship,
  type StudentProfile,
  type UpdateStudentPayload,
} from "@/lib/api";
import {
  BLOOD_GROUPS,
  GENDER_LABELS,
  RELATIONSHIP_LABELS,
  STATUS_LABELS,
  useAcademicOptions,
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
  action,
  children,
}: {
  step: number;
  title: string;
  description: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="space-y-3">
      <div className="flex items-start justify-between gap-3">
        <div className="flex items-start gap-2.5 min-w-0">
          <span className="h-6 w-6 shrink-0 rounded-full bg-primary/10 text-primary text-xs font-semibold flex items-center justify-center">
            {step}
          </span>
          <div className="min-w-0">
            <h3 className="text-sm font-semibold text-foreground">{title}</h3>
            <p className="text-xs text-muted-foreground">{description}</p>
          </div>
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

function GuardianFields({
  idPrefix,
  value,
  onChange,
}: {
  idPrefix: string;
  value: GuardianForm;
  onChange: (value: GuardianForm) => void;
}) {
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Field id={`${idPrefix}-name`} label="Full name">
        <Input
          id={`${idPrefix}-name`}
          required
          maxLength={150}
          placeholder="Anil Nair"
          value={value.full_name}
          onChange={(e) => onChange({ ...value, full_name: e.target.value })}
        />
      </Field>
      <Field id={`${idPrefix}-relationship`} label="Relationship">
        <Select
          value={value.relationship}
          onValueChange={(relationship) =>
            onChange({
              ...value,
              relationship: relationship as GuardianRelationship,
            })
          }
        >
          <SelectTrigger id={`${idPrefix}-relationship`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {Object.entries(RELATIONSHIP_LABELS).map(([key, label]) => (
              <SelectItem key={key} value={key}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <Field
        id={`${idPrefix}-email`}
        label="Email"
        hint="An existing guardian with this email is linked instead of duplicated."
      >
        <Input
          id={`${idPrefix}-email`}
          type="email"
          required
          maxLength={255}
          placeholder="parent@example.com"
          value={value.email}
          onChange={(e) => onChange({ ...value, email: e.target.value })}
        />
      </Field>
      <Field id={`${idPrefix}-phone`} label="Phone">
        <Input
          id={`${idPrefix}-phone`}
          type="tel"
          required
          maxLength={50}
          placeholder="+91 98765 43210"
          value={value.phone}
          onChange={(e) => onChange({ ...value, phone: e.target.value })}
        />
      </Field>
    </div>
  );
}

interface GuardianForm {
  full_name: string;
  email: string;
  phone: string;
  relationship: GuardianRelationship;
}

const EMPTY_GUARDIAN: GuardianForm = {
  full_name: "",
  email: "",
  phone: "",
  relationship: "guardian",
};

interface StudentForm {
  full_name: string;
  email: string;
  admission_number: string;
  roll_number: string;
  gender: Gender;
  date_of_birth: string;
  blood_group: string;
  grade: string;
  section: string;
  enrollment_status: EnrollmentStatus;
  emergency_contact: string;
  address: string;
  withGuardian: boolean;
  guardian: GuardianForm;
}

const EMPTY_STUDENT: StudentForm = {
  full_name: "",
  email: "",
  admission_number: "",
  roll_number: "",
  gender: "unspecified",
  date_of_birth: "",
  blood_group: NONE,
  grade: NONE,
  section: NONE,
  enrollment_status: "active",
  emergency_contact: "",
  address: "",
  withGuardian: true,
  guardian: EMPTY_GUARDIAN,
};

function formFromProfile(student: StudentProfile): StudentForm {
  return {
    ...EMPTY_STUDENT,
    full_name: student.full_name,
    email: student.email,
    admission_number: student.admission_number,
    roll_number: student.roll_number,
    gender: student.gender,
    date_of_birth: student.date_of_birth ?? "",
    blood_group: student.blood_group || NONE,
    grade: student.grade_id ? String(student.grade_id) : NONE,
    section: student.section_id ? String(student.section_id) : NONE,
    enrollment_status: student.enrollment_status,
    emergency_contact: student.emergency_contact,
    address: student.address,
    withGuardian: false,
  };
}

function toPayload(form: StudentForm): UpdateStudentPayload {
  return {
    full_name: form.full_name,
    admission_number: form.admission_number,
    roll_number: form.roll_number,
    gender: form.gender,
    date_of_birth: form.date_of_birth || undefined,
    blood_group: form.blood_group === NONE ? "" : form.blood_group,
    grade_id: form.grade === NONE ? null : Number(form.grade),
    section_id: form.section === NONE ? null : Number(form.section),
    enrollment_status: form.enrollment_status,
    emergency_contact: form.emergency_contact,
    address: form.address,
  };
}

// Shared success/error handling: refresh students and section counts, confirm, close.
function useStudentMutation<P>(
  mutationFn: (payload: P) => Promise<StudentProfile>,
  successTitle: (student: StudentProfile) => string,
  errorTitle: string,
  onDone: (student: StudentProfile) => void,
) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: async (student) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["students"] }),
        queryClient.invalidateQueries({ queryKey: ["academics"] }),
      ]);
      toast.success(successTitle(student));
      onDone(student);
    },
    onError: (err) => {
      toast.error(errorTitle, { description: apiErrorMessage(err) });
    },
  });
}

/**
 * Enrols a new student, or edits one when `student` is given. Editing keeps the
 * sign-in email fixed and manages guardians separately.
 */
export function StudentFormDialog({
  open,
  onOpenChange,
  student,
  onSaved,
}: DialogProps & {
  student?: StudentProfile;
  onSaved?: (student: StudentProfile) => void;
}) {
  const isEdit = Boolean(student);
  const [form, setForm] = useState(EMPTY_STUDENT);
  const { grades, currentTerm, sections } = useAcademicOptions();

  const done = (saved: StudentProfile) => {
    onOpenChange(false);
    onSaved?.(saved);
  };
  const enroll = useStudentMutation(
    api.enrollStudent,
    (s) => `${s.full_name} enrolled`,
    "Could not enrol student",
    done,
  );
  const update = useStudentMutation(
    (payload: UpdateStudentPayload) => api.updateStudent(student!.id, payload),
    (s) => `${s.full_name} updated`,
    "Could not update student",
    done,
  );
  const mutation = isEdit ? update : enroll;

  useEffect(() => {
    if (open) setForm(student ? formFromProfile(student) : EMPTY_STUDENT);
  }, [open, student]);

  const gradeSections = sections.filter(
    (s) => String(s.grade_id) === form.grade && s.status === "active",
  );
  // A student kept in a section from another term still needs it listed
  const keepsOtherSection =
    student?.section_id &&
    form.section === String(student.section_id) &&
    !gradeSections.some((s) => s.id === student.section_id);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    const payload = toPayload(form);
    if (isEdit) {
      update.mutate(payload);
      return;
    }
    const guardian: GuardianPayload | undefined = form.withGuardian
      ? form.guardian
      : undefined;
    enroll.mutate({ ...payload, email: form.email, guardian });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl max-h-[90vh] overflow-y-auto">
        <form onSubmit={handleSubmit} className="space-y-6">
          <DialogHeader>
            <DialogTitle>
              {isEdit ? `Edit ${student!.full_name}` : "Enroll new student"}
            </DialogTitle>
            <DialogDescription>
              {isEdit
                ? "Update the student's record and class placement."
                : "Creates the student's account and profile, places them in a section and links their guardian."}
            </DialogDescription>
          </DialogHeader>

          <FormSection
            step={1}
            title="Student details"
            description="Identity and demographics."
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="student-name" label="Full name">
                <Input
                  id="student-name"
                  required
                  maxLength={150}
                  placeholder="Priya Nair"
                  value={form.full_name}
                  onChange={(e) =>
                    setForm({ ...form, full_name: e.target.value })
                  }
                />
              </Field>
              <Field
                id="student-email"
                label="Email"
                hint={
                  isEdit
                    ? "The sign-in email cannot be changed here."
                    : undefined
                }
              >
                <Input
                  id="student-email"
                  type="email"
                  required
                  disabled={isEdit}
                  maxLength={255}
                  placeholder="priya.nair@school.edu"
                  value={form.email}
                  onChange={(e) => setForm({ ...form, email: e.target.value })}
                />
              </Field>
              <Field id="student-admission" label="Admission No.">
                <Input
                  id="student-admission"
                  required
                  maxLength={50}
                  placeholder="ADM-2026-0042"
                  value={form.admission_number}
                  onChange={(e) =>
                    setForm({ ...form, admission_number: e.target.value })
                  }
                />
              </Field>
              <Field id="student-roll" label="Roll No.">
                <Input
                  id="student-roll"
                  maxLength={50}
                  placeholder="Optional"
                  value={form.roll_number}
                  onChange={(e) =>
                    setForm({ ...form, roll_number: e.target.value })
                  }
                />
              </Field>
              <Field id="student-gender" label="Gender">
                <Select
                  value={form.gender}
                  onValueChange={(gender) =>
                    setForm({ ...form, gender: gender as Gender })
                  }
                >
                  <SelectTrigger id="student-gender">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {Object.entries(GENDER_LABELS).map(([key, label]) => (
                      <SelectItem key={key} value={key}>
                        {label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field id="student-dob" label="Date of birth">
                <Input
                  id="student-dob"
                  type="date"
                  max={new Date().toISOString().slice(0, 10)}
                  value={form.date_of_birth}
                  onChange={(e) =>
                    setForm({ ...form, date_of_birth: e.target.value })
                  }
                />
              </Field>
              <Field id="student-blood" label="Blood group">
                <Select
                  value={form.blood_group}
                  onValueChange={(blood_group) =>
                    setForm({ ...form, blood_group })
                  }
                >
                  <SelectTrigger id="student-blood">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Not recorded</SelectItem>
                    {BLOOD_GROUPS.map((group) => (
                      <SelectItem key={group} value={group}>
                        {group}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field
                id="student-emergency"
                label="Emergency contact"
                hint={
                  isEdit
                    ? undefined
                    : "Defaults to the guardian's phone if left blank."
                }
              >
                <Input
                  id="student-emergency"
                  type="tel"
                  maxLength={50}
                  placeholder="+91 98765 43210"
                  value={form.emergency_contact}
                  onChange={(e) =>
                    setForm({ ...form, emergency_contact: e.target.value })
                  }
                />
              </Field>
              <div className="sm:col-span-2">
                <Field id="student-address" label="Address">
                  <Textarea
                    id="student-address"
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

          <FormSection
            step={2}
            title="Class placement"
            description={
              currentTerm
                ? `Sections from ${currentTerm.name}.`
                : "No current academic term — only a grade can be assigned."
            }
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field id="student-grade" label="Grade">
                <Select
                  value={form.grade}
                  onValueChange={(grade) =>
                    setForm({ ...form, grade, section: NONE })
                  }
                >
                  <SelectTrigger id="student-grade">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Not assigned</SelectItem>
                    {grades.map((grade) => (
                      <SelectItem key={grade.id} value={String(grade.id)}>
                        {grade.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
              <Field id="student-section" label="Section">
                <Select
                  value={form.section}
                  disabled={form.grade === NONE}
                  onValueChange={(section) => setForm({ ...form, section })}
                >
                  <SelectTrigger id="student-section">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={NONE}>Not assigned</SelectItem>
                    {keepsOtherSection && (
                      <SelectItem value={String(student!.section_id)}>
                        {student!.class_name ??
                          `Section ${student!.section_name}`}
                      </SelectItem>
                    )}
                    {gradeSections.map((section) => {
                      const isCurrent = section.id === student?.section_id;
                      const full =
                        section.enrolled_count >= section.capacity &&
                        !isCurrent;
                      return (
                        <SelectItem
                          key={section.id}
                          value={String(section.id)}
                          disabled={full}
                        >
                          Section {section.section_name} ·{" "}
                          {full
                            ? "Full"
                            : `${section.capacity - section.enrolled_count} seats left`}
                        </SelectItem>
                      );
                    })}
                  </SelectContent>
                </Select>
              </Field>
              {isEdit && (
                <Field id="student-status" label="Enrollment status">
                  <Select
                    value={form.enrollment_status}
                    onValueChange={(status) =>
                      setForm({
                        ...form,
                        enrollment_status: status as EnrollmentStatus,
                      })
                    }
                  >
                    <SelectTrigger id="student-status">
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

          {!isEdit && (
            <FormSection
              step={3}
              title="Primary guardian"
              description="The first point of contact for this student."
              action={
                <div className="flex items-center gap-2 shrink-0">
                  <Label htmlFor="student-with-guardian" className="text-xs">
                    Add guardian
                  </Label>
                  <Switch
                    id="student-with-guardian"
                    checked={form.withGuardian}
                    onCheckedChange={(withGuardian) =>
                      setForm({ ...form, withGuardian })
                    }
                  />
                </div>
              }
            >
              {form.withGuardian ? (
                <GuardianFields
                  idPrefix="student-guardian"
                  value={form.guardian}
                  onChange={(guardian) => setForm({ ...form, guardian })}
                />
              ) : (
                <p className="text-xs text-muted-foreground rounded-xl border border-dashed border-border/70 px-3 py-4 text-center">
                  Guardians can be linked later from the student's profile.
                </p>
              )}
            </FormSection>
          )}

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
                  : "Enroll student"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Links a new or existing guardian (by email) to a student. */
export function LinkGuardianDialog({
  open,
  onOpenChange,
  student,
}: DialogProps & { student: StudentProfile }) {
  const [guardian, setGuardian] = useState(EMPTY_GUARDIAN);
  const [isPrimary, setIsPrimary] = useState(false);
  const [canPickup, setCanPickup] = useState(true);
  const mutation = useStudentMutation(
    (payload: GuardianForm) =>
      api.linkGuardian(student.id, {
        guardian: payload,
        is_primary: isPrimary,
        can_pickup: canPickup,
      }),
    () => `Guardian linked to ${student.full_name}`,
    "Could not link guardian",
    () => onOpenChange(false),
  );

  useEffect(() => {
    if (open) {
      setGuardian(EMPTY_GUARDIAN);
      // The first guardian is primary by default
      setIsPrimary(student.guardians.length === 0);
      setCanPickup(true);
    }
  }, [open, student.guardians.length]);

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    mutation.mutate(guardian);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={handleSubmit} className="space-y-4">
          <DialogHeader>
            <DialogTitle>Link a guardian</DialogTitle>
            <DialogDescription>
              Add a parent or guardian for {student.full_name}. Siblings can
              share a guardian by using the same email.
            </DialogDescription>
          </DialogHeader>
          <GuardianFields
            idPrefix="link-guardian"
            value={guardian}
            onChange={setGuardian}
          />
          <div className="space-y-3 rounded-xl border border-border/70 p-3">
            <div className="flex items-center justify-between gap-3">
              <div>
                <Label htmlFor="link-primary">Primary guardian</Label>
                <p className="text-[11px] text-muted-foreground">
                  Replaces the current primary contact.
                </p>
              </div>
              <Switch
                id="link-primary"
                checked={isPrimary}
                onCheckedChange={setIsPrimary}
              />
            </div>
            <div className="flex items-center justify-between gap-3">
              <Label htmlFor="link-pickup">Authorized for pickup</Label>
              <Switch
                id="link-pickup"
                checked={canPickup}
                onCheckedChange={setCanPickup}
              />
            </div>
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => onOpenChange(false)}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={mutation.isPending}>
              {mutation.isPending ? "Linking…" : "Link guardian"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
