import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  api,
  type GradebookClass,
  type GradebookWard,
  type StudentListItem,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sectionLabel } from "../lib";

// Stable empty lists, so effects depending on them do not rerun every render
const NO_SECTIONS: GradebookClass[] = [];
const NO_STUDENTS: StudentListItem[] = [];

// The most students the list endpoint returns at once
const STUDENT_PAGE = 100;

/** Every student of a section, however many pages that takes. */
async function sectionStudents(sectionId: number) {
  const all: StudentListItem[] = [];
  for (let page = 1; ; page++) {
    const res = await api.getStudents({
      section_id: sectionId,
      limit: STUDENT_PAGE,
      page,
    });
    all.push(...res.items);
    if (res.items.length < STUDENT_PAGE || all.length >= res.total) return all;
  }
}

/** The institution's terms; undefined means the current term. */
export function TermSelect({
  value,
  onChange,
  className = "w-full sm:w-72",
}: {
  value: number | undefined;
  onChange: (termId: number) => void;
  className?: string;
}) {
  const { user } = useAuth();
  const terms = useQuery({
    queryKey: ["academics", "terms", user.institution_id],
    queryFn: api.getAcademicTerms,
  });
  const shown = value ?? terms.data?.find((t) => t.is_current)?.id;
  return (
    <Select
      value={shown !== undefined ? String(shown) : undefined}
      onValueChange={(v) => onChange(Number(v))}
      disabled={!terms.data?.length}
    >
      <SelectTrigger className={className} aria-label="Academic term">
        <SelectValue placeholder={terms.data ? "No terms" : "Loading terms…"} />
      </SelectTrigger>
      <SelectContent>
        {terms.data?.map((t) => (
          <SelectItem key={t.id} value={String(t.id)}>
            {t.name}
            {t.is_current ? " · current" : ""}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/** A parent's children, shown only when there is more than one. */
export function WardSelect({
  wards,
  value,
  onChange,
}: {
  wards: GradebookWard[] | undefined;
  value: number;
  onChange: (studentId: number) => void;
}) {
  if (!wards || wards.length < 2) return null;
  return (
    <Select value={String(value)} onValueChange={(v) => onChange(Number(v))}>
      <SelectTrigger className="w-full sm:w-64" aria-label="Child">
        <SelectValue placeholder="Choose a child" />
      </SelectTrigger>
      <SelectContent>
        {wards.map((w) => (
          <SelectItem key={w.student_id} value={String(w.student_id)}>
            {w.full_name}
            {w.class_name ? ` · ${w.class_name}` : ""}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * Faculty choose a section of the term, then one of its students. Opens on the
 * section of the student already chosen (as one named in the URL), else on the
 * first section and student, so there is always something to show.
 */
export function StudentPicker({
  termId,
  studentId,
  onStudentChange,
}: {
  termId: number | undefined;
  studentId: number | undefined;
  onStudentChange: (studentId: number | undefined) => void;
}) {
  const { user } = useAuth();
  const [sectionId, setSectionId] = useState<number | undefined>();

  const classes = useQuery({
    queryKey: ["gradebook", "classes", user.institution_id, termId],
    queryFn: () => api.getGradebookClasses(termId),
  });
  const students = useQuery({
    queryKey: ["students", "section", user.institution_id, sectionId],
    queryFn: () => sectionStudents(sectionId!),
    enabled: sectionId !== undefined,
  });

  // Where a student chosen before the picker opened sits
  const chosen = useQuery({
    queryKey: ["students", "profile", user.institution_id, studentId],
    queryFn: () => api.getStudentById(studentId!),
    enabled: studentId !== undefined && sectionId === undefined,
    retry: false,
  });

  const sections = classes.data?.sections ?? NO_SECTIONS;
  useEffect(() => {
    if (!sections.length || sections.some((s) => s.section_id === sectionId))
      return;
    // Wait for the chosen student's section, unless they cannot be looked up
    if (chosen.isLoading) return;
    const own = chosen.data?.section_id;
    setSectionId(
      own != null && sections.some((s) => s.section_id === own)
        ? own
        : sections[0].section_id,
    );
  }, [sections, sectionId, chosen.isLoading, chosen.data]);

  const items = students.data ?? NO_STUDENTS;
  // A new section's list replaces the student only once it arrives, so the
  // student shown until then is still one of the last section's
  useEffect(() => {
    if (!students.data) return;
    if (!items.some((s) => s.id === studentId)) onStudentChange(items[0]?.id);
  }, [students.data, items, studentId, onStudentChange]);

  return (
    <div className="flex flex-col gap-2 sm:flex-row">
      <Select
        value={sectionId !== undefined ? String(sectionId) : undefined}
        onValueChange={(v) => setSectionId(Number(v))}
        disabled={sections.length === 0}
      >
        <SelectTrigger className="w-full sm:w-56" aria-label="Section">
          <SelectValue
            placeholder={classes.data ? "No sections" : "Loading sections…"}
          />
        </SelectTrigger>
        <SelectContent>
          {sections.map((s) => (
            <SelectItem key={s.section_id} value={String(s.section_id)}>
              {sectionLabel(s.class_name, s.section_name)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={studentId !== undefined ? String(studentId) : undefined}
        onValueChange={(v) => onStudentChange(Number(v))}
        disabled={items.length === 0}
      >
        <SelectTrigger className="w-full sm:w-64" aria-label="Student">
          <SelectValue
            placeholder={
              sectionId === undefined || students.isLoading
                ? "Loading students…"
                : "No students in this section"
            }
          />
        </SelectTrigger>
        <SelectContent>
          {items.map((s) => (
            <SelectItem key={s.id} value={String(s.id)}>
              {s.full_name}
              {s.roll_number ? ` · Roll ${s.roll_number}` : ""}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
