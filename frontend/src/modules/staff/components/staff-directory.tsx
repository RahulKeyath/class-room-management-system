import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  BookOpen,
  Building2,
  ChevronLeft,
  ChevronRight,
  Library,
  Search,
  UserCheck,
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
import { api, apiErrorMessage, type StaffStatus } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { initials } from "@/lib/utils";
import {
  EMPLOYMENT_LABELS,
  STATUS_BADGE_CLASSES,
  STATUS_LABELS,
  canAssignCourses,
  canManageStaff,
  useDebouncedValue,
  useDepartments,
  workloadLabel,
} from "../lib";
import { CourseCatalogDialog, StaffFormDialog } from "./staff-dialogs";
import { StaffProfileSheet } from "./staff-profile-sheet";

const PAGE_SIZE = 20;
// Radix Select reserves the empty string, so "all" needs its own value
const ALL = "all";

type StatusTab = StaffStatus | typeof ALL;
const STATUS_TABS: { value: StatusTab; label: string }[] = [
  { value: ALL, label: "All" },
  { value: "active", label: "Active" },
  { value: "on_leave", label: "On Leave" },
  { value: "resigned", label: "Resigned" },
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

export function StaffDirectory() {
  const { user } = useAuth();
  const canManage = canManageStaff(user.role);
  const canAssign = canAssignCourses(user.role);
  const departments = useDepartments();

  const [search, setSearch] = useState("");
  const [departmentId, setDepartmentId] = useState(ALL);
  const [status, setStatus] = useState<StatusTab>(ALL);
  const [page, setPage] = useState(1);
  const [dialog, setDialog] = useState<"onboard" | "catalog" | null>(null);
  const [profileId, setProfileId] = useState<number | null>(null);
  const [profileOpen, setProfileOpen] = useState(false);

  const q = useDebouncedValue(search.trim());

  // Any filter change starts again from the first page
  useEffect(() => setPage(1), [q, departmentId, status]);

  const params = {
    q: q || undefined,
    department_id: departmentId === ALL ? undefined : Number(departmentId),
    status,
    page,
    limit: PAGE_SIZE,
  };
  const list = useQuery({
    queryKey: ["staff", "list", user.institution_id, params],
    queryFn: () => api.getStaff(params),
    placeholderData: keepPreviousData,
  });
  const stats = useQuery({
    queryKey: ["staff", "stats", user.institution_id],
    queryFn: api.getStaffStats,
  });

  const hasFilters = Boolean(search) || departmentId !== ALL || status !== ALL;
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
    setDepartmentId(ALL);
    setStatus(ALL);
  };

  const s = stats.data;
  const coverage =
    s && s.active_sections > 0
      ? Math.round((s.covered_sections / s.active_sections) * 100)
      : null;

  return (
    <div className="space-y-6">
      {/* ── Header ───────────────────────────────────────────── */}
      <div className="flex flex-col sm:flex-row sm:items-end justify-between gap-3">
        <div className="min-w-0">
          <h1 className="text-2xl font-bold tracking-tight text-foreground">
            Staff & Faculty
          </h1>
          <p className="text-sm text-muted-foreground">
            Employee records, departments, and teaching assignments.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            variant="outline"
            onClick={() => setDialog("catalog")}
          >
            <Library className="h-4 w-4" />
            Manage Courses
          </Button>
          {canManage && (
            <Button size="sm" onClick={() => setDialog("onboard")}>
              <UserPlus className="h-4 w-4" />
              Add Faculty / Staff
            </Button>
          )}
        </div>
      </div>

      {/* ── Context summary ──────────────────────────────────── */}
      <div className="grid gap-3 grid-cols-2 xl:grid-cols-4">
        {s ? (
          <>
            <MetricCard
              label="Total Faculty"
              value={s.total.toLocaleString()}
              hint={`${s.active} active · ${s.on_leave} on leave`}
              icon={Users}
            />
            <MetricCard
              label="Active Teachers"
              value={s.active_teachers.toLocaleString()}
              hint="Teaching accounts currently active"
              icon={UserCheck}
            />
            <MetricCard
              label="Departments"
              value={s.departments.toLocaleString()}
              hint="Represented among current staff"
              icon={Building2}
            />
            <MetricCard
              label="Course Coverage"
              value={coverage === null ? "—" : `${coverage}%`}
              hint={
                s.active_sections > 0
                  ? `${s.covered_sections} of ${s.active_sections} sections · ${s.active_assignments} subjects assigned`
                  : "No active sections this term"
              }
              icon={BookOpen}
            />
          </>
        ) : (
          [0, 1, 2, 3].map((i) => (
            <Skeleton key={i} className="h-28 rounded-2xl" />
          ))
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
                placeholder="Search by name, employee ID or designation…"
                aria-label="Search staff"
                value={search}
                maxLength={100}
                onChange={(e) => setSearch(e.target.value)}
                className="pl-8 h-9"
              />
            </div>
            <Select value={departmentId} onValueChange={setDepartmentId}>
              <SelectTrigger className="h-9 md:w-48" aria-label="Department">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={ALL}>All departments</SelectItem>
                {departments.map((d) => (
                  <SelectItem key={d.id} value={String(d.id)}>
                    {d.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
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
              <AlertTitle>Could not load staff</AlertTitle>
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
                  <TableHead className="pl-4">Faculty</TableHead>
                  <TableHead className="hidden md:table-cell">
                    Department & Role
                  </TableHead>
                  <TableHead className="hidden sm:table-cell">
                    Teaching Workload
                  </TableHead>
                  <TableHead className="hidden lg:table-cell">
                    Employment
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
                  list.data.items.map((member) => {
                    const workload = workloadLabel(
                      member.homeroom_sections,
                      member.assigned_courses_count,
                    );
                    return (
                      <TableRow
                        key={member.id}
                        tabIndex={0}
                        className="cursor-pointer focus-visible:outline-none focus-visible:bg-muted/60"
                        onClick={() => openProfile(member.id)}
                        onKeyDown={(e) => {
                          if (e.key === "Enter" || e.key === " ") {
                            e.preventDefault();
                            openProfile(member.id);
                          }
                        }}
                      >
                        <TableCell className="pl-4">
                          <div className="flex items-center gap-2.5 min-w-0">
                            <Avatar className="h-9 w-9 shrink-0">
                              <AvatarFallback className="bg-primary/10 text-primary text-xs font-semibold">
                                {initials(member.full_name)}
                              </AvatarFallback>
                            </Avatar>
                            <div className="min-w-0">
                              <p className="font-medium text-foreground truncate">
                                {member.full_name}
                              </p>
                              <div className="flex items-center gap-1.5 min-w-0">
                                <Badge
                                  variant="outline"
                                  className="font-mono font-normal text-[10px] px-1.5 py-0 shrink-0"
                                >
                                  {member.employee_id}
                                </Badge>
                                <span className="text-xs text-muted-foreground truncate">
                                  {member.email}
                                </span>
                              </div>
                            </div>
                          </div>
                        </TableCell>
                        <TableCell className="hidden md:table-cell">
                          <div className="flex flex-wrap gap-1">
                            {member.department_name && (
                              <Badge
                                variant="secondary"
                                className="font-normal whitespace-nowrap"
                              >
                                {member.department_name}
                              </Badge>
                            )}
                            <Badge
                              variant="outline"
                              className="font-normal whitespace-nowrap"
                            >
                              {member.designation}
                            </Badge>
                          </div>
                        </TableCell>
                        <TableCell className="hidden sm:table-cell">
                          {workload ? (
                            <div className="space-y-0.5">
                              <Badge
                                variant="outline"
                                className="font-normal bg-primary/5 border-primary/20 text-foreground whitespace-normal"
                              >
                                {workload}
                              </Badge>
                              {member.weekly_periods > 0 && (
                                <p className="text-[11px] text-muted-foreground tabular-nums">
                                  {member.weekly_periods} periods/wk
                                </p>
                              )}
                            </div>
                          ) : (
                            <span className="text-xs text-muted-foreground italic">
                              {member.role === "teacher"
                                ? "No classes this term"
                                : "Non-teaching"}
                            </span>
                          )}
                        </TableCell>
                        <TableCell className="hidden lg:table-cell">
                          <span className="text-xs text-foreground">
                            {EMPLOYMENT_LABELS[member.employment_type]}
                          </span>
                        </TableCell>
                        <TableCell className="pr-4">
                          <Badge
                            variant="outline"
                            className={STATUS_BADGE_CLASSES[member.status]}
                          >
                            {STATUS_LABELS[member.status]}
                          </Badge>
                        </TableCell>
                      </TableRow>
                    );
                  })
                ) : (
                  <TableRow className="hover:bg-transparent">
                    <TableCell colSpan={5} className="py-12 text-center">
                      <Users className="h-8 w-8 mx-auto text-muted-foreground/60 mb-2" />
                      <p className="text-sm font-medium text-foreground">
                        {hasFilters
                          ? "No staff match these filters"
                          : "No staff on record yet"}
                      </p>
                      <p className="text-xs text-muted-foreground mt-1">
                        {hasFilters
                          ? "Try a different search or clear the filters."
                          : canManage
                            ? "Add your first faculty member to get started."
                            : "Staff will appear here once onboarded."}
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
                  : "0 staff"}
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

      <StaffProfileSheet
        staffId={profileId}
        open={profileOpen}
        onOpenChange={setProfileOpen}
        canManage={canManage}
        canAssign={canAssign}
      />
      <CourseCatalogDialog
        open={dialog === "catalog"}
        onOpenChange={(o) => setDialog(o ? "catalog" : null)}
        canEdit={canAssign}
      />
      {canManage && (
        <StaffFormDialog
          open={dialog === "onboard"}
          onOpenChange={(o) => setDialog(o ? "onboard" : null)}
          onSaved={(member) => openProfile(member.id)}
        />
      )}
    </div>
  );
}
