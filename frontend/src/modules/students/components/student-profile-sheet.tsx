import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  AlertCircle,
  CalendarDays,
  Droplet,
  GraduationCap,
  HeartPulse,
  Mail,
  MapPin,
  Pencil,
  Phone,
  ShieldCheck,
  UserPlus,
  type LucideIcon,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { api, apiErrorMessage, type GuardianInfo } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn, initials } from "@/lib/utils";
import {
  GENDER_LABELS,
  RELATIONSHIP_LABELS,
  STATUS_BADGE_CLASSES,
  STATUS_LABELS,
  ageFrom,
  formatDate,
  placementLabel,
} from "../lib";
import { LinkGuardianDialog, StudentFormDialog } from "./student-dialogs";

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

function GuardianCard({ guardian }: { guardian: GuardianInfo }) {
  return (
    <div className="rounded-xl border border-border/70 bg-card p-3 space-y-2.5">
      <div className="flex items-start gap-2.5">
        <Avatar className="h-9 w-9 shrink-0">
          <AvatarFallback className="bg-primary/10 text-primary text-xs font-semibold">
            {initials(guardian.full_name)}
          </AvatarFallback>
        </Avatar>
        <div className="min-w-0 flex-1">
          <p className="text-sm font-semibold text-foreground truncate">
            {guardian.full_name}
          </p>
          <div className="flex flex-wrap items-center gap-1 mt-0.5">
            <Badge variant="secondary" className="font-normal">
              {RELATIONSHIP_LABELS[guardian.relationship] ??
                guardian.relationship}
            </Badge>
            {guardian.is_primary && <Badge>Primary</Badge>}
            {guardian.can_pickup && (
              <Badge variant="outline" className="gap-1 font-normal">
                <ShieldCheck className="h-3 w-3" />
                Pickup
              </Badge>
            )}
          </div>
        </div>
      </div>
      <div className="grid gap-1.5 text-xs">
        <a
          href={`tel:${guardian.phone}`}
          className="flex items-center gap-2 text-foreground hover:text-primary"
        >
          <Phone className="h-3.5 w-3.5 text-muted-foreground" />
          {guardian.phone}
          {guardian.alternate_phone && (
            <span className="text-muted-foreground">
              · {guardian.alternate_phone}
            </span>
          )}
        </a>
        <a
          href={`mailto:${guardian.email}`}
          className="flex items-center gap-2 text-foreground hover:text-primary min-w-0"
        >
          <Mail className="h-3.5 w-3.5 text-muted-foreground shrink-0" />
          <span className="truncate">{guardian.email}</span>
        </a>
        {guardian.occupation && (
          <p className="text-muted-foreground pl-5.5">{guardian.occupation}</p>
        )}
      </div>
    </div>
  );
}

export function StudentProfileSheet({
  studentId,
  open,
  onOpenChange,
  canManage,
}: {
  studentId: number | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  canManage: boolean;
}) {
  const { user, can } = useAuth();
  // Linking guardians is its own permission, apart from editing the profile
  const canLinkGuardian = can("students.guardians");
  const [dialog, setDialog] = useState<"edit" | "guardian" | null>(null);

  const {
    data: student,
    isLoading,
    isError,
    error,
    refetch,
  } = useQuery({
    queryKey: ["students", "profile", user.institution_id, studentId],
    queryFn: () => api.getStudentById(studentId!),
    enabled: studentId !== null,
  });

  const placement = student
    ? placementLabel(student.grade_name, student.section_name)
    : null;

  return (
    <>
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetContent className="w-full sm:max-w-lg overflow-y-auto p-0">
          {isLoading || (!student && !isError) ? (
            <div className="p-6 space-y-4">
              <SheetHeader className="sr-only">
                <SheetTitle>Loading student</SheetTitle>
                <SheetDescription>Loading the student profile</SheetDescription>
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
          ) : isError || !student ? (
            <div className="p-6">
              <SheetHeader className="sr-only">
                <SheetTitle>Student unavailable</SheetTitle>
                <SheetDescription>
                  The profile could not be loaded
                </SheetDescription>
              </SheetHeader>
              <Alert variant="destructive" className="mt-6">
                <AlertCircle className="h-4 w-4" />
                <AlertTitle>Could not load this student</AlertTitle>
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
                        {initials(student.full_name)}
                      </AvatarFallback>
                    </Avatar>
                    <div className="min-w-0 text-left">
                      <SheetTitle className="truncate">
                        {student.full_name}
                      </SheetTitle>
                      <SheetDescription className="truncate">
                        {student.email}
                      </SheetDescription>
                      <div className="flex flex-wrap items-center gap-1.5 mt-1.5">
                        <Badge
                          variant="outline"
                          className={
                            STATUS_BADGE_CLASSES[student.enrollment_status]
                          }
                        >
                          {STATUS_LABELS[student.enrollment_status]}
                        </Badge>
                        <Badge
                          variant="outline"
                          className="font-mono font-normal"
                        >
                          {student.admission_number}
                        </Badge>
                      </div>
                    </div>
                  </div>
                </SheetHeader>
                {(canManage || canLinkGuardian) && (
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
                    {canLinkGuardian && (
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() => setDialog("guardian")}
                      >
                        <UserPlus className="h-4 w-4" />
                        Link guardian
                      </Button>
                    )}
                  </div>
                )}
              </div>

              <div className="p-6 space-y-6">
                {/* ── Academic ──────────────────────────────── */}
                <ProfileSection title="Academic" icon={GraduationCap}>
                  <DetailGrid>
                    <Detail
                      label="Class"
                      value={placement ?? "Not placed"}
                      wide
                    />
                    <Detail label="Term" value={student.term_name} />
                    <Detail label="Room" value={student.room_number || null} />
                    <Detail
                      label="Class teacher"
                      value={
                        student.class_teacher_name &&
                        (student.class_teacher_email ? (
                          <a
                            href={`mailto:${student.class_teacher_email}`}
                            className="hover:text-primary"
                          >
                            {student.class_teacher_name}
                          </a>
                        ) : (
                          student.class_teacher_name
                        ))
                      }
                    />
                    <Detail label="Roll No." value={student.roll_number} />
                    <Detail
                      label="Enrolled"
                      value={formatDate(student.enrolled_at)}
                    />
                  </DetailGrid>
                </ProfileSection>

                {/* ── Demographics ──────────────────────────── */}
                <ProfileSection title="Demographics" icon={HeartPulse}>
                  <DetailGrid>
                    <Detail
                      label="Date of birth"
                      value={
                        student.date_of_birth && (
                          <span className="flex items-center gap-1.5">
                            <CalendarDays className="h-3.5 w-3.5 text-muted-foreground" />
                            {formatDate(student.date_of_birth)}
                            <span className="text-muted-foreground font-normal">
                              ({ageFrom(student.date_of_birth)} yrs)
                            </span>
                          </span>
                        )
                      }
                    />
                    <Detail
                      label="Gender"
                      value={GENDER_LABELS[student.gender]}
                    />
                    <Detail
                      label="Blood group"
                      value={
                        student.blood_group && (
                          <span className="flex items-center gap-1.5">
                            <Droplet className="h-3.5 w-3.5 text-destructive" />
                            {student.blood_group}
                          </span>
                        )
                      }
                    />
                    <Detail
                      label="Emergency contact"
                      value={
                        student.emergency_contact && (
                          <a
                            href={`tel:${student.emergency_contact}`}
                            className="hover:text-primary"
                          >
                            {student.emergency_contact}
                          </a>
                        )
                      }
                    />
                    <Detail
                      label="Address"
                      value={
                        student.address && (
                          <span className="flex items-start gap-1.5">
                            <MapPin className="h-3.5 w-3.5 mt-0.5 text-muted-foreground shrink-0" />
                            {student.address}
                          </span>
                        )
                      }
                      wide
                    />
                  </DetailGrid>
                </ProfileSection>

                {/* ── Guardians ─────────────────────────────── */}
                <ProfileSection
                  title={`Guardians (${student.guardians.length})`}
                  icon={ShieldCheck}
                >
                  {student.guardians.length > 0 ? (
                    <div className="space-y-2.5">
                      {student.guardians.map((guardian) => (
                        <GuardianCard key={guardian.id} guardian={guardian} />
                      ))}
                    </div>
                  ) : (
                    <p className="text-xs text-muted-foreground rounded-xl border border-dashed border-border/70 px-3 py-4 text-center">
                      No guardians linked yet
                    </p>
                  )}
                </ProfileSection>
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>

      {student && (
        <>
          {canManage && (
            <StudentFormDialog
              open={dialog === "edit"}
              onOpenChange={(o) => setDialog(o ? "edit" : null)}
              student={student}
            />
          )}
          {canLinkGuardian && (
            <LinkGuardianDialog
              open={dialog === "guardian"}
              onOpenChange={(o) => setDialog(o ? "guardian" : null)}
              student={student}
            />
          )}
        </>
      )}
    </>
  );
}
