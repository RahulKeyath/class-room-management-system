import { useEffect, useMemo, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ChevronsUpDown, School, Search, UserRound } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { api, type GradebookClass } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { sectionLabel } from "../lib";

// A stable empty list, so memos depending on it do not rerun every render
const NO_SECTIONS: GradebookClass[] = [];

// Radix Select reserves the empty string, so "all" needs its own value
const ALL = "all";

// How many matches a search lists; a narrower search finds the rest
const MATCHES = 20;

function useDebounced<T>(value: T, ms: number) {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), ms);
    return () => clearTimeout(timer);
  }, [value, ms]);
  return debounced;
}

/**
 * How administrators find one student: a grade and section narrow a search by
 * name, admission or roll number. Nothing is chosen for them, so until they
 * pick a student the page shows the whole school (or the grade chosen).
 */
export function AdminStudentFilter({
  termId,
  gradeId,
  onGradeChange,
  studentId,
  studentName,
  onStudentChange,
}: {
  termId: number | undefined;
  gradeId: number | undefined;
  onGradeChange: (gradeId: number | undefined) => void;
  studentId: number | undefined;
  studentName: string | undefined;
  onStudentChange: (studentId: number | undefined) => void;
}) {
  const { user } = useAuth();
  const [sectionId, setSectionId] = useState<number | undefined>();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const search = useDebounced(query.trim(), 250);

  const classes = useQuery({
    queryKey: ["gradebook", "classes", user.institution_id, termId],
    queryFn: () => api.getGradebookClasses(termId),
  });
  const sections = classes.data?.sections ?? NO_SECTIONS;
  // Sections come in grade order
  const grades = useMemo(() => {
    const seen = new Map<number, string>();
    for (const s of sections) seen.set(s.grade_id, s.grade_name);
    return [...seen].map(([id, name]) => ({ id, name }));
  }, [sections]);
  const shownSections = sections.filter(
    (s) => gradeId === undefined || s.grade_id === gradeId,
  );

  const params = {
    q: search || undefined,
    grade_id: gradeId,
    section_id: sectionId,
    limit: MATCHES,
  };
  const matches = useQuery({
    queryKey: ["students", "search", user.institution_id, params],
    queryFn: () => api.getStudents(params),
    enabled: open,
    placeholderData: keepPreviousData,
  });
  const found = matches.data?.items ?? [];

  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap">
      <Select
        value={gradeId !== undefined ? String(gradeId) : ALL}
        onValueChange={(v) => {
          onGradeChange(v === ALL ? undefined : Number(v));
          setSectionId(undefined);
        }}
      >
        <SelectTrigger className="w-full sm:w-40" aria-label="Grade">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>All grades</SelectItem>
          {grades.map((g) => (
            <SelectItem key={g.id} value={String(g.id)}>
              {g.name}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        value={sectionId !== undefined ? String(sectionId) : ALL}
        onValueChange={(v) => setSectionId(v === ALL ? undefined : Number(v))}
      >
        <SelectTrigger className="w-full sm:w-48" aria-label="Section">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>All sections</SelectItem>
          {shownSections.map((s) => (
            <SelectItem key={s.section_id} value={String(s.section_id)}>
              {sectionLabel(s.class_name, s.section_name)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button
            variant="outline"
            role="combobox"
            aria-expanded={open}
            aria-label="Find a student"
            className="w-full justify-between font-normal sm:w-72"
          >
            <span className="flex min-w-0 items-center gap-2">
              {studentId !== undefined ? (
                <UserRound className="h-4 w-4 shrink-0" />
              ) : (
                <Search className="h-4 w-4 shrink-0 text-muted-foreground" />
              )}
              <span
                className={
                  studentId !== undefined
                    ? "truncate"
                    : "truncate text-muted-foreground"
                }
              >
                {studentId !== undefined
                  ? (studentName ?? "Selected student")
                  : "Find a student…"}
              </span>
            </span>
            <ChevronsUpDown className="h-4 w-4 shrink-0 opacity-50" />
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-[var(--radix-popover-trigger-width)] min-w-72 p-0">
          {/* Matched by the server, so the list is not filtered again here */}
          <Command shouldFilter={false}>
            <CommandInput
              value={query}
              onValueChange={setQuery}
              placeholder="Name, admission or roll number"
            />
            <CommandList>
              <CommandEmpty>
                {matches.isFetching ? "Searching…" : "No students match"}
              </CommandEmpty>
              {found.length > 0 && (
                <CommandGroup
                  heading={
                    matches.data && matches.data.total > found.length
                      ? `First ${found.length} of ${matches.data.total} · narrow the search`
                      : undefined
                  }
                >
                  {found.map((s) => (
                    <CommandItem
                      key={s.id}
                      value={String(s.id)}
                      onSelect={() => {
                        onStudentChange(s.id);
                        setOpen(false);
                      }}
                    >
                      <div className="min-w-0">
                        <p className="truncate font-medium">{s.full_name}</p>
                        <p className="truncate text-xs text-muted-foreground">
                          {[
                            s.class_name,
                            s.admission_number,
                            s.roll_number && `Roll ${s.roll_number}`,
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </p>
                      </div>
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </div>
  );
}

/** Says whose records are shown, with the way back to the school overview. */
export function SelectedStudentBanner({
  name,
  onClear,
  clearLabel,
}: {
  name: string | undefined;
  onClear: () => void;
  clearLabel: string;
}) {
  return (
    <div className="no-print flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2 text-sm">
      <span className="flex items-center gap-2">
        <UserRound className="h-4 w-4 shrink-0 text-primary" />
        Viewing individual records for
        <span className="font-semibold">{name ?? "the selected student"}</span>
      </span>
      <Button variant="outline" size="sm" onClick={onClear}>
        <School className="mr-2 h-4 w-4" />
        {clearLabel}
      </Button>
    </div>
  );
}
