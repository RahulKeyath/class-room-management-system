import { useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  BookOpen,
  Briefcase,
  CalendarDays,
  GraduationCap,
  Mail,
  MapPin,
  Pencil,
  Phone,
  Plus,
  School,
  Trash2,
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
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { api, apiErrorMessage, type CourseAssignment } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn, initials } from "@/lib/utils";
import {
  EMPLOYMENT_LABELS,
  STATUS_BADGE_CLASSES,
  STATUS_LABELS,
  formatDate,
} from "../lib";
import { AssignCourseDialog, StaffFormDialog } from "./staff-dialogs";

function ProfileSection({
  title,
  icon: Icon,
  action,
  children,
}: {
  title: string;
  icon: LucideIcon;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          <Icon className="h-3.5 w-3.5" />
          {title}
        </h3>
        {action}
      </div>
      {children}
    </section>
  );
}

function DetailGrid({ children }: { children: ReactNode }) {
  return (
    <dl className="grid grid-cols-2 gap-x-4 gap-y-3 rounded-xl border border-border/70 bg-card p-3">
      {children}
    </dl>
  );
}

function Detail({
  label,
  value,
  wide,
}: {
  label: string;
  value: ReactNode;
  wide?: boolean;
}) {
  return (
    <div className={cn("min-w-0", wide && "col-span-2")}>
      <dt className="text-[11px] text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium text-foreground break-words">
        {value || <span className="text-muted-foreground font-normal">—</span>}
      </dd>
    </div>
  );
}

function EmptyNote({ children }: { children: ReactNode }) {
  return (
    <p className="text-xs text-muted-foreground rounded-xl border border-dashed border-border/70 px-3 py-4 text-center">
      {children}
    </p>
  );
}

function AssignmentRow({
  assignment,
  onRemove,
}: {
  assignment: CourseAssignment;
  onRemove?: () => void;
}) {
  return (
    <li className="flex items-center gap-3 px-3 py-2.5">
      <div className="h-8 w-8 shrink-0 rounded-lg bg-primary/10 text-primary flex items-center justify-center">
        <BookOpen className="h-4 w-4" />
      </div>
      <div className="min-w-0 flex-1">
        <p className="text-sm font-medium text-foreground truncate">
          {assignment.course_name}
          <span className="ml-1.5 font-mono text-[11px] text-muted-foreground">
            {assignment.course_code}
          </span>
        </p>
        <p className="text-xs text-muted-foreground truncate">
          {assignment.grade_name} • Section {assignment.section_name} ·{" "}
          {assignment.periods_per_week} periods/wk
          {!assignment.is_current_term && ` · ${assignment.term_name}`}
        </p>
      </div>
      {assignment.status !== "active" && (
        <Badge variant="secondary" className="capitalize">
          {assignment.status}
        </Badge>
      )}
      {onRemove && (
        <Button
          variant="ghost"
          size="icon"
          className="h-8 w-8 text-muted-foreground hover:text-destructive"
          aria-label={`Remove ${assignment.course_name} from ${assignment.grade_name} Section ${assignment.section_name}`}
          onClick={onRemove}
        >
          <Trash2 className="h-4 w-4" />
        </Button>
      )}
    </li>
  );
}

export function StaffProfileSheet({
  staffId,
  open,
  onOpenChange,
  canManage,
  canAssign,
}: {
  staffId: number | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  canManage: boolean;
  canAssign: boolean;
}) {
  const { user } = useAuth();
  const queryClient = useQueryClient();
  const [dialog, setDialog] = useState<"edit" | "assign" | null>(null);
  const [removing, setRemoving] = useState<CourseAssignment | null>(null);

  const {
    data: staff,
    isLoading,
    isError,
    error,
    refetch,
  } = useQuery({
    queryKey: ["staff", "profile", user.institution_id, staffId],
    queryFn: () => api.getStaffById(staffId!),
    enabled: staffId !== null,
  });

  const remove = useMutation({
    mutationFn: (assignment: CourseAssignment) =>
      api.deleteCourseAssignment(assignment.id),
    onSuccess: async (_, assignment) => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["staff"] }),
        queryClient.invalidateQueries({ queryKey: ["courses"] }),
      ]);
      toast.success(`${assignment.course_name} unassigned`);
      setRemoving(null);
    },
    onError: (err) => {
      toast.error("Could not remove subject", {
        description: apiErrorMessage(err),
      });
    },
  });

  const currentCourses = staff?.courses.filter((c) => c.is_current_term) ?? [];
  const otherCourses = staff?.courses.filter((c) => !c.is_current_term) ?? [];
  const weeklyPeriods = currentCourses
    .filter((c) => c.status === "active")
    .reduce((sum, c) => sum + c.periods_per_week, 0);
  const isActive = staff?.status === "active" || staff?.status === "on_leave";

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent className="w-full sm:max-w-lg overflow-y-auto p-0">
          {isLoading || (!staff && !isError) ? (
            <div className="p-6 space-y-4">
              <SheetHeader className="sr-only">
                <SheetTitle>Loading staff member</SheetTitle>
                <SheetDescription>Loading the staff profile</SheetDescription>
              </SheetHeader>
              <div className="flex items-center gap-3">
                <Skeleton className="h-14 w-14 rounded-full" />
                <div className="space-y-2 flex-1">
                  <Skeleton className="h-5 w-40" />
                  <Skeleton className="h-4 w-56" />
                </div>
              </div>
              <Skeleton className="h-28 w-full rounded-xl" />
              <Skeleton className="h-28 w-full rounded-xl" />
            </div>
          ) : isError || !staff ? (
            <div className="p-6">
              <SheetHeader className="sr-only">
                <SheetTitle>Staff member unavailable</SheetTitle>
                <SheetDescription>
                  The profile could not be loaded
                </SheetDescription>
              </SheetHeader>
              <Alert variant="destructive" className="mt-6">
                <AlertCircle className="h-4 w-4" />
                <AlertTitle>Could not load this staff member</AlertTitle>
                <AlertDescription className="space-y-2">
                  <p>{apiErrorMessage(error)}</p>
                  <Button variant="outline" size="sm" onClick={() => refetch()}>
                    Try again
                  </Button>
                </AlertDescription>
              </Alert>
            </div>
          ) : (
            <>
              {/* ── Identity header ───────────────────────────── */}
              <div className="border-b border-border/70 bg-muted/30 p-6 pr-12">
                <SheetHeader className="space-y-0">
                  <div className="flex items-center gap-3">
                    <Avatar className="h-14 w-14 shrink-0">
                      <AvatarFallback className="bg-primary/10 text-primary text-lg font-semibold">
                        {initials(staff.full_name)}
                      </AvatarFallback>
                    </Avatar>
                    <div className="min-w-0 text-left">
                      <SheetTitle className="truncate">
                        {staff.full_name}
                      </SheetTitle>
                      <SheetDescription className="truncate">
                        {staff.designation}
                        {staff.department_name && ` · ${staff.department_name}`}
                      </SheetDescription>
                      <div className="flex flex-wrap items-center gap-1.5 mt-1.5">
                        <Badge
                          variant="outline"
                          className={STATUS_BADGE_CLASSES[staff.status]}
                        >
                          {STATUS_LABELS[staff.status]}
                        </Badge>
                        <Badge
                          variant="outline"
                          className="font-mono font-normal"
                        >
                          {staff.employee_id}
                        </Badge>
                        <Badge variant="secondary" className="font-normal">
                          {EMPLOYMENT_LABELS[staff.employment_type]}
                        </Badge>
                      </div>
                    </div>
                  </div>
                </SheetHeader>
                <div className="flex flex-wrap gap-x-4 gap-y-1.5 mt-4 text-xs">
                  <a
                    href={`mailto:${staff.email}`}
                    className="flex items-center gap-1.5 text-foreground hover:text-primary min-w-0"
                  >
                    <Mail className="h-3.5 w-3.5 text-muted-foreground shrink-0" />
                    <span className="truncate">{staff.email}</span>
                  </a>
                  {staff.phone && (
                    <a
                      href={`tel:${staff.phone}`}
                      className="flex items-center gap-1.5 text-foreground hover:text-primary"
                    >
                      <Phone className="h-3.5 w-3.5 text-muted-foreground" />
                      {staff.phone}
                    </a>
                  )}
                </div>
                {(canManage || canAssign) && (
                  <div className="flex gap-2 mt-4">
                    {canManage && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setDialog("edit")}
                      >
                        <Pencil className="h-4 w-4" />
                        Edit
                      </Button>
                    )}
                    {canAssign && isActive && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setDialog("assign")}
                      >
                        <Plus className="h-4 w-4" />
                        Assign subject
                      </Button>
                    )}
                  </div>
                )}
              </div>

              <div className="p-6 space-y-6">
                {/* ── Academic workload ─────────────────────── */}
                <ProfileSection
                  title="Academic Workload"
                  icon={GraduationCap}
                  action={
                    weeklyPeriods > 0 && (
                      <span className="text-[11px] text-muted-foreground tabular-nums">
                        {weeklyPeriods} periods/wk this term
                      </span>
                    )
                  }
                >
                  {staff.homerooms.length > 0 && (
                    <div className="flex flex-wrap gap-1.5">
                      {staff.homerooms.map((h) => (
                        <Badge
                          key={h.section_id}
                          variant="outline"
                          className="gap-1 font-normal"
                        >
                          <School className="h-3 w-3" />
                          Class Teacher · {h.grade_name} • {h.section_name}
                          <span className="text-muted-foreground">
                            ({h.enrolled_count} students
                            {!h.is_current_term && `, ${h.term_name}`})
                          </span>
                        </Badge>
                      ))}
                    </div>
                  )}
                  {staff.courses.length > 0 ? (
                    <div className="space-y-3">
                      {currentCourses.length > 0 && (
                        <ul className="divide-y divide-border/70 rounded-xl border border-border/70 bg-card">
                          {currentCourses.map((a) => (
                            <AssignmentRow
                              key={a.id}
                              assignment={a}
                              onRemove={
                                canAssign ? () => setRemoving(a) : undefined
                              }
                            />
                          ))}
                        </ul>
                      )}
                      {otherCourses.length > 0 && (
                        <>
                          <p className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">
                            Other terms
                          </p>
                          <ul className="divide-y divide-border/70 rounded-xl border border-border/70 bg-card">
                            {otherCourses.map((a) => (
                              <AssignmentRow
                                key={a.id}
                                assignment={a}
                                onRemove={
                                  canAssign ? () => setRemoving(a) : undefined
                                }
                              />
                            ))}
                          </ul>
                        </>
                      )}
                    </div>
                  ) : (
                    <EmptyNote>
                      {staff.role === "teacher"
                        ? "No subjects assigned yet"
                        : "No teaching duties"}
                    </EmptyNote>
                  )}
                </ProfileSection>

                {/* ── Employment ────────────────────────────── */}
                <ProfileSection title="Employment" icon={Briefcase}>
                  <DetailGrid>
                    <Detail label="Department" value={staff.department_name} />
                    <Detail
                      label="Account role"
                      value={<span className="capitalize">{staff.role}</span>}
                    />
                    <Detail
                      label="Qualification"
                      value={staff.qualification}
                      wide
                    />
                    <Detail
                      label="Specialization"
                      value={staff.specialization}
                      wide
                    />
                    <Detail
                      label="Joined"
                      value={
                        <span className="flex items-center gap-1.5">
                          <CalendarDays className="h-3.5 w-3.5 text-muted-foreground" />
                          {formatDate(staff.joining_date)}
                        </span>
                      }
                    />
                    <Detail
                      label="Employment type"
                      value={EMPLOYMENT_LABELS[staff.employment_type]}
                    />
                  </DetailGrid>
                </ProfileSection>

                {/* ── Contact ───────────────────────────────── */}
                <ProfileSection title="Contact" icon={Phone}>
                  <DetailGrid>
                    <Detail
                      label="Phone"
                      value={
                        staff.phone && (
                          <a
                            href={`tel:${staff.phone}`}
                            className="hover:text-primary"
                          >
                            {staff.phone}
                          </a>
                        )
                      }
                    />
                    <Detail
                      label="Emergency contact"
                      value={
                        staff.emergency_contact && (
                          <a
                            href={`tel:${staff.emergency_contact}`}
                            className="hover:text-primary"
                          >
                            {staff.emergency_contact}
                          </a>
                        )
                      }
                    />
                    <Detail
                      label="Address"
                      value={
                        staff.address && (
                          <span className="flex items-start gap-1.5">
                            <MapPin className="h-3.5 w-3.5 mt-0.5 text-muted-foreground shrink-0" />
                            {staff.address}
                          </span>
                        )
                      }
                      wide
                    />
                  </DetailGrid>
                </ProfileSection>
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>

      {staff && canManage && (
        <StaffFormDialog
          open={dialog === "edit"}
          onOpenChange={(o) => setDialog(o ? "edit" : null)}
          staff={staff}
        />
      )}
      {staff && canAssign && (
        <AssignCourseDialog
          open={dialog === "assign"}
          onOpenChange={(o) => setDialog(o ? "assign" : null)}
          staff={staff}
        />
      )}
      <AlertDialog
        open={removing !== null}
        onOpenChange={(o) => !o && setRemoving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove this subject?</AlertDialogTitle>
            <AlertDialogDescription>
              {removing &&
                `${staff?.full_name} will no longer teach ${removing.course_name} to ${removing.grade_name} • Section ${removing.section_name}.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={remove.isPending}>
              Cancel
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={remove.isPending}
              onClick={(e) => {
                // Keep the dialog open until the request settles
                e.preventDefault();
                if (removing) remove.mutate(removing);
              }}
            >
              {remove.isPending ? "Removing…" : "Remove"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
