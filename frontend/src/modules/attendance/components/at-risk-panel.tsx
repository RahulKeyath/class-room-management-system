import { useQuery } from "@tanstack/react-query";
import { AlertCircle, HeartPulse, ShieldAlert } from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { api, apiErrorMessage } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { STATUS_META, rateTone, sectionLabel } from "../lib";

/** Students attending under 90% of at least three marked days this term. */
export function AtRiskPanel() {
  const { user } = useAuth();
  const atRisk = useQuery({
    queryKey: ["attendance", "at-risk", user.institution_id],
    queryFn: () => api.getAtRiskStudents(),
  });

  if (atRisk.error) {
    return (
      <Alert variant="destructive">
        <AlertCircle className="h-4 w-4" />
        <AlertTitle>Alerts unavailable</AlertTitle>
        <AlertDescription>{apiErrorMessage(atRisk.error)}</AlertDescription>
      </Alert>
    );
  }
  if (!atRisk.data) {
    return <Skeleton className="h-64 w-full rounded-2xl" />;
  }

  const { term, students } = atRisk.data;
  return (
    <div className="rounded-2xl border border-border/80 bg-card shadow-xs">
      <div className="flex items-start gap-3 border-b border-border/70 p-4 sm:p-5">
        <ShieldAlert className="mt-0.5 h-5 w-5 shrink-0 text-rose-600" />
        <div>
          <h2 className="font-semibold">Chronic absence alerts</h2>
          <p className="text-sm text-muted-foreground">
            {term.name}: students attending under 90% of their marked homeroom
            days, after at least three. Late arrivals count as attended.
          </p>
        </div>
      </div>
      {students.length === 0 ? (
        <div className="flex flex-col items-center gap-2 py-14 text-center">
          <HeartPulse className="h-8 w-8 text-emerald-600" />
          <p className="text-sm font-medium">No students at risk</p>
          <p className="text-sm text-muted-foreground">
            Everyone is attending at least 90% of their recorded days.
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Student</TableHead>
                <TableHead>Class</TableHead>
                <TableHead className="text-right">Days</TableHead>
                <TableHead className="text-right">Absent</TableHead>
                <TableHead className="text-right">Late</TableHead>
                <TableHead className="text-right">Excused</TableHead>
                <TableHead className="text-right">Attendance</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {students.map((s) => (
                <TableRow key={s.student_id}>
                  <TableCell>
                    <p className="font-medium">{s.full_name}</p>
                    <p className="text-xs text-muted-foreground">
                      {s.admission_number}
                    </p>
                  </TableCell>
                  <TableCell className="whitespace-nowrap text-sm">
                    {s.class_name
                      ? sectionLabel(s.class_name, s.section_name)
                      : "Unplaced"}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {s.total_days}
                  </TableCell>
                  <TableCell
                    className={cn(
                      "text-right font-medium tabular-nums",
                      STATUS_META.absent.text,
                    )}
                  >
                    {s.absent_days}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {s.late_days}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {s.excused_days}
                  </TableCell>
                  <TableCell
                    className={cn(
                      "text-right font-semibold tabular-nums",
                      rateTone(s.attendance_percentage),
                    )}
                  >
                    {s.attendance_percentage}%
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}
