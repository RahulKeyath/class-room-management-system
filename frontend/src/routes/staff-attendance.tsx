import { useCallback } from "react";
import { createFileRoute } from "@tanstack/react-router";

import { PermissionGuard } from "@/components/route-guard";
import { useAuth } from "@/lib/auth-context";
import { StaffAttendanceCenter } from "@/modules/staff-attendance/staff-attendance-center";
import {
  isStaffAttendanceTab,
  isYmd,
  type StaffAttendanceTab,
} from "@/modules/staff-attendance/lib";

type StaffAttendanceSearch = {
  /** The tab shown */
  tab?: StaffAttendanceTab;
  /** The register's and cover's day, YYYY-MM-DD */
  date?: string;
  /** One leave request to open on arrival (a deep link) */
  leave?: number;
};

function positiveId(v: unknown): number | undefined {
  const id = Number(v);
  return Number.isSafeInteger(id) && id > 0 ? id : undefined;
}

export const Route = createFileRoute("/staff-attendance")({
  // A tab, a day and a leave request to open (each left out if invalid).
  // The institution is never a parameter: it is the signed-in account's
  validateSearch: (search: Record<string, unknown>): StaffAttendanceSearch => {
    const leave = positiveId(search.leave);
    return {
      ...(isStaffAttendanceTab(search.tab) ? { tab: search.tab } : {}),
      ...(isYmd(search.date) ? { date: search.date } : {}),
      ...(leave !== undefined ? { leave } : {}),
    };
  },
  head: () => ({
    meta: [
      { title: "Staff Attendance — Classroom Suite" },
      {
        name: "description",
        content:
          "Staff attendance: the daily register, check-in, leave requests and approvals, and substitute cover for absent teachers.",
      },
    ],
  }),
  component: StaffAttendancePage,
});

function StaffAttendancePage() {
  const { user } = useAuth();
  return (
    <PermissionGuard path="/staff-attendance">
      <InstitutionStaffAttendance key={user.institution_id} />
    </PermissionGuard>
  );
}

// Keyed by institution (above), so a different tenant never inherits the
// previous drafts, filters or cached view
function InstitutionStaffAttendance() {
  const { tab, date, leave } = Route.useSearch();
  const navigate = Route.useNavigate();
  const onLinkHandled = useCallback(
    () =>
      void navigate({
        // Set, never deleted: the key is cleared once the request is shown
        search: (prev) => ({ ...prev, leave: undefined }),
        replace: true,
      }),
    [navigate],
  );
  const onTabChange = useCallback(
    (next: StaffAttendanceTab) =>
      void navigate({
        search: (prev) => ({ ...prev, tab: next }),
        replace: true,
      }),
    [navigate],
  );
  const onDateChange = useCallback(
    (next: string) =>
      void navigate({
        search: (prev) => ({ ...prev, date: next }),
        replace: true,
      }),
    [navigate],
  );
  return (
    <StaffAttendanceCenter
      tab={tab}
      onTabChange={onTabChange}
      date={date}
      onDateChange={onDateChange}
      openLeaveId={leave}
      onLinkHandled={onLinkHandled}
    />
  );
}
