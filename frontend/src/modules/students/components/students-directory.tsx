import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  Award,
  ChevronLeft,
  ChevronRight,
  GraduationCap,
  Mail,
  Phone,
  Search,
  UserCheck,
  UserMinus,
  UserPlus,
  Users,
  X,
  type LucideIcon,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  api,
  apiErrorMessage,
  type EnrollmentStatus,
  type StudentStats,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { initials } from "@/lib/utils";
import {
  RELATIONSHIP_LABELS,
  STATUS_BADGE_CLASSES,
  STATUS_LABELS,
  canManageStudents,
  placementLabel,
  useAcademicOptions,
  useDebouncedValue,
} from "../lib";
import { StudentFormDialog } from "./student-dialogs";
import { StudentProfileSheet } from "./student-profile-sheet";

const PAGE_SIZE = 20;
// Radix Select reserves the empty string, so "all" needs its own value
const ALL = "all";

type StatusTab = EnrollmentStatus | typeof ALL;
const STATUS_TABS: { value: StatusTab; label: string }[] = [
  { value: ALL, label: "All" },
  { value: "active", label: "Active" },
  { value: "inactive", label: "Inactive" },
  { value: "graduated", label: "Graduated" },
];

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

function GradeRoster({ stats }: { stats: StudentStats }) {
  const rows = [
    ...stats.by_grade
      .filter((g) => g.count > 0)
      .map((g) => ({
        key: String(g.grade_id),
        label: g.grade_name,
        count: g.count,
      })),
    ...(stats.unplaced > 0
      ? [{ key: "unplaced", label: "Not placed", count: stats.unplaced }]
      : []),
  ];
  const max = Math.max(1, ...rows.map((r) => r.count));

  return (
    <div className="p-4 rounded-2xl bg-card border border-border/80 shadow-xs min-w-0">
      <div className="flex items-center justify-between gap-2 mb-3">
        <span className="text-xs font-semibold text-muted-foreground uppercase tracking-wider">
          Grade Roster
        </span>
        <span className="text-[11px] text-muted-foreground">
          Active students
        </span>
      </div>
      {rows.length > 0 ? (
        <ul className="space-y-2 max-h-40 overflow-y-auto pr-1">
          {rows.map((row) => (
            <li
              key={row.key}
              className="grid grid-cols-[5.5rem_1fr_2rem] items-center gap-2 text-xs"
            >
              <span className="truncate text-foreground">{row.label}</span>
              <div className="h-1.5 rounded-full bg-muted overflow-hidden">
                <div
                  className="h-full rounded-full bg-primary"
                  style={{ width: `${(row.count / max) * 100}%` }}
                />
              </div>
              <span className="text-right font-medium tabular-nums">
                {row.count}
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-xs text-muted-foreground py-6 text-center">
          No active students yet
        </p>
      )}
    </div>
  );
}

export function StudentsDirectory() {
  const { user, permissions } = useAuth();
  const canManage = canManageStudents(permissions);
  const { grades, sections } = useAcademicOptions();

  const [search, setSearch] = useState("");
  const [gradeId, setGradeId] = useState(ALL);
  const [sectionId, setSectionId] = useState(ALL);
  const [status, setStatus] = useState<StatusTab>(ALL);
  const [page, setPage] = useState(1);
  const [enrollOpen, setEnrollOpen] = useState(false);
  const [profileId, setProfileId] = useState<number | null>(null);
  const [profileOpen, setProfileOpen] = useState(false);

  const q = useDebouncedValue(search.trim());

  // Any filter change starts again from the first page
  useEffect(() => setPage(1), [q, gradeId, sectionId, status]);

  const params = {
    q: q || undefined,
    grade_id: gradeId === ALL ? undefined : Number(gradeId),
    section_id: sectionId === ALL ? undefined : Number(sectionId),
    status,
    page,
    limit: PAGE_SIZE,
  };
  const list = useQuery({
    queryKey: ["students", "list", user.institution_id, params],
    queryFn: () => api.getStudents(params),
    placeholderData: keepPreviousData,
  });
  const stats = useQuery({
    queryKey: ["students", "stats", user.institution_id],
    queryFn: api.getStudentStats,
  });

  const gradeSections = sections.filter((s) => String(s.grade_id) === gradeId);
  const hasFilters = Boolean(search) || gradeId !== ALL || status !== ALL;
  const total = list.data?.total ?? 0;
  const pageCount = Math.max(1, Math.ceil(total / PAGE_SIZE));
  const firstShown = total === 0 ? 0 : (page - 1) * PAGE_SIZE + 1;
  const lastShown = Math.min(page * PAGE_SIZE, total);

  const openProfile = (id: number) => {
    setProfileId(id);
    setProfileOpen(true);
  };
  const clearFilters = () => {
    setSearch("");
    setGradeId(ALL);
    setSectionId(ALL);
    setStatus(ALL);
  };

  const s = stats.data;
  const exits = s ? s.inactive + s.transferred : 0;

  return (
    <div className="space-y-6">
      {/* ── Header ───────────────────────────────────────────── */}
      <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-2xl font-bold tracking-tight text-foreground">
            Students
          </h1>
          <p className="text-sm text-muted-foreground">
            Enrollment records, class placement, and guardian contacts.
          </p>
        </div>
        {canManage && (
          <Button size="sm" onClick={() => setEnrollOpen(true)}>
            <UserPlus className="h-4 w-4" />
            Enroll New Student
          </Button>
        )}
      </div>

      {/* ── Context summary ──────────────────────────────────── */}
      <div className="grid gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)]">
        <div className="grid gap-3 grid-cols-2 xl:grid-cols-4 content-start">
          {s ? (
            <>
              <MetricCard
                label="Total Enrolled"
                value={s.total.toLocaleString()}
                hint="All student records"
                icon={Users}
              />
              <MetricCard
                label="Active"
                value={s.active.toLocaleString()}
                hint={
                  s.total > 0
                    ? `${Math.round((s.active / s.total) * 100)}% of the student body`
                    : "No students yet"
                }
                icon={UserCheck}
              />
              <MetricCard
                label="Graduated"
                value={s.graduated.toLocaleString()}
                hint="Alumni on record"
                icon={Award}
              />
              <MetricCard
                label="Inactive"
                value={exits.toLocaleString()}
                hint={`${s.transferred} transferred out`}
                icon={UserMinus}
              />
            </>
          ) : (
            [0, 1, 2, 3].map((i) => (
              <Skeleton key={i} className="h-28 rounded-2xl" />
            ))
          )}
        </div>
        {s ? (
          <GradeRoster stats={s} />
        ) : (
          <Skeleton className="h-28 lg:h-full rounded-2xl" />
        )}
      </div>

      {/* ── Directory ────────────────────────────────────────── */}
      <div className="rounded-2xl bg-card border border-border/80 shadow-xs">
        <div className="p-3 sm:p-4 border-b border-border/70 space-y-3">
          <Tabs value={status} onValueChange={(v) => setStatus(v as StatusTab)}>
            <TabsList className="w-full sm:w-auto overflow-x-auto justify-start">
              {STATUS_TABS.map((tab) => (
                <TabsTrigger key={tab.value} value={tab.value}>
                  {tab.label}
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <div className="flex flex-col md:flex-row gap-2">
            <div className="relative flex-1 min-w-0">
              <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 h-4 w-4 text-muted-foreground" />
              <Input
                placeholder="Search by name, admission or roll number…"
                aria-label="Search students"
                value={search}
                maxLength={100}
                onChange={(e) => setSearch(e.target.value)}
                className="pl-8 h-9"
              />
            </div>
            <div className="grid grid-cols-2 md:flex gap-2">
              <Select
                value={gradeId}
                onValueChange={(v) => {
                  setGradeId(v);
                  setSectionId(ALL);
                }}
              >
                <SelectTrigger className="h-9 md:w-40" aria-label="Grade">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All grades</SelectItem>
                  {grades.map((grade) => (
                    <SelectItem key={grade.id} value={String(grade.id)}>
                      {grade.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={sectionId}
                disabled={gradeId === ALL || gradeSections.length === 0}
                onValueChange={setSectionId}
              >
                <SelectTrigger className="h-9 md:w-40" aria-label="Section">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={ALL}>All sections</SelectItem>
                  {gradeSections.map((section) => (
                    <SelectItem key={section.id} value={String(section.id)}>
                      Section {section.section_name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {hasFilters && (
              <Button
                variant="ghost"
                size="sm"
                className="h-9 self-start md:self-auto"
                onClick={clearFilters}
              >
                <X className="h-4 w-4" />
                Clear
              </Button>
            )}
          </div>
        </div>

        {list.isError ? (
          <div className="p-4">
            <Alert variant="destructive">
              <AlertCircle className="h-4 w-4" />
              <AlertTitle>Could not load students</AlertTitle>
              <AlertDescription className="space-y-2">
                <p>{apiErrorMessage(list.error)}</p>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => list.refetch()}
                >
                  Try again
                </Button>
              </AlertDescription>
            </Alert>
          </div>
        ) : (
          <>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="pl-4">Student</TableHead>
                  <TableHead className="hidden sm:table-cell">
                    Admission
                  </TableHead>
                  <TableHead>Class</TableHead>
                  <TableHead className="hidden lg:table-cell">
                    Primary Guardian
                  </TableHead>
                  <TableHead className="pr-4">Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody
                className={list.isPlaceholderData ? "opacity-60" : undefined}
              >
                {list.isLoading ? (
                  Array.from({ length: 5 }, (_, i) => (
                    <TableRow key={i}>
                      <TableCell colSpan={5} className="px-4">
                        <Skeleton className="h-9 w-full" />
                      </TableCell>
                    </TableRow>
                  ))
                ) : list.data && list.data.items.length > 0 ? (
                  list.data.items.map((student) => {
                    const placement = placementLabel(
                      student.grade_name,
                      student.section_name,
                    );
                    const guardian = student.primary_guardian;
                    return (
                      <TableRow
                        key={student.id}
                        tabIndex={0}
                        className="cursor-pointer focus-visible:outline-none focus-visible:bg-muted/60"
                        onClick={() => openProfile(student.id)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            openProfile(student.id);
                          }
                        }}
                      >
                        <TableCell className="pl-4">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <Avatar className="h-9 w-9 shrink-0">
                              <AvatarFallback className="bg-primary/10 text-primary text-xs font-semibold">
                                {initials(student.full_name)}
                              </AvatarFallback>
                            </Avatar>
                            <div className="min-w-0">
                              <p className="font-medium text-foreground truncate">
                                {student.full_name}
                              </p>
                              <p className="text-xs text-muted-foreground truncate">
                                {student.email}
                              </p>
                            </div>
                          </div>
                        </TableCell>
                        <TableCell className="hidden sm:table-cell">
                          <p className="font-mono text-xs text-foreground">
                            {student.admission_number}
                          </p>
                          {student.roll_number && (
                            <p className="text-[11px] text-muted-foreground">
                              Roll {student.roll_number}
                            </p>
                          )}
                        </TableCell>
                        <TableCell>
                          {placement ? (
                            <Badge
                              variant="secondary"
                              className="font-normal whitespace-nowrap"
                            >
                              {placement}
                            </Badge>
                          ) : (
                            <span className="text-xs text-muted-foreground italic">
                              Not placed
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="hidden lg:table-cell">
                          {guardian ? (
                            <div className="min-w-0 space-y-0.5">
                              <p className="text-sm text-foreground truncate">
                                {guardian.full_name}
                                <span className="text-xs text-muted-foreground">
                                  {" "}
                                  ·{" "}
                                  {RELATIONSHIP_LABELS[guardian.relationship] ??
                                    guardian.relationship}
                                </span>
                              </p>
                              <div className="flex items-center gap-3 text-xs">
                                <a
                                  href={`tel:${guardian.phone}`}
                                  onClick={(e) => e.stopPropagation()}
                                  className="flex items-center gap-1 text-muted-foreground hover:text-primary"
                                >
                                  <Phone className="h-3 w-3" />
                                  {guardian.phone}
                                </a>
                                <a
                                  href={`mailto:${guardian.email}`}
                                  onClick={(e) => e.stopPropagation()}
                                  title={guardian.email}
                                  aria-label={`Email ${guardian.full_name}`}
                                  className="text-muted-foreground hover:text-primary"
                                >
                                  <Mail className="h-3 w-3" />
                                </a>
                              </div>
                            </div>
                          ) : (
                            <span className="text-xs text-muted-foreground italic">
                              No guardian linked
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="pr-4">
                          <Badge
                            variant="outline"
                            className={
                              STATUS_BADGE_CLASSES[student.enrollment_status]
                            }
                          >
                            {STATUS_LABELS[student.enrollment_status]}
                          </Badge>
                        </TableCell>
                      </TableRow>
                    );
                  })
                ) : (
                  <TableRow className="hover:bg-transparent">
                    <TableCell colSpan={5} className="py-12 text-center">
                      <GraduationCap className="h-8 w-8 mx-auto text-muted-foreground/60 mb-2" />
                      <p className="text-sm font-medium text-foreground">
                        {hasFilters
                          ? "No students match these filters"
                          : "No students enrolled yet"}
                      </p>
                      <p className="text-xs text-muted-foreground mt-1">
                        {hasFilters
                          ? "Try a different search or clear the filters."
                          : canManage
                            ? "Enroll your first student to get started."
                            : "Students will appear here once enrolled."}
                      </p>
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>

            <div className="flex items-center justify-between gap-3 px-4 py-3 border-t border-border/70 text-xs text-muted-foreground">
              <span className="tabular-nums">
                {total > 0
                  ? `Showing ${firstShown}–${lastShown} of ${total.toLocaleString()}`
                  : "0 students"}
              </span>
              <div className="flex items-center gap-1">
                <Button
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  aria-label="Previous page"
                  disabled={page <= 1}
                  onClick={() => setPage(page - 1)}
                >
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <span className="px-2 tabular-nums">
                  {page} / {pageCount}
                </span>
                <Button
                  variant="outline"
                  size="icon"
                  className="h-8 w-8"
                  aria-label="Next page"
                  disabled={page >= pageCount}
                  onClick={() => setPage(page + 1)}
                >
                  <ChevronRight className="h-4 w-4" />
                </Button>
              </div>
            </div>
          </>
        )}
      </div>

      <StudentProfileSheet
        studentId={profileId}
        open={profileOpen}
        onOpenChange={setProfileOpen}
        canManage={canManage}
      />
      {canManage && (
        <StudentFormDialog
          open={enrollOpen}
          onOpenChange={setEnrollOpen}
          onSaved={(student) => openProfile(student.id)}
        />
      )}
    </div>
  );
}
