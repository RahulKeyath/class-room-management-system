import { useEffect, useState } from "react";
import {
  keepPreviousData,
  useQuery,
  type UseQueryResult,
} from "@tanstack/react-query";

import { api, type DashboardSummary } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { DASHBOARD_SUMMARY_KEY } from "./lib";

/*
 * The dashboard's data: one request for every card, answered by
 * GET /api/v1/dashboard/summary in a single database transaction, instead of
 * a request (and pooled connection) per card. The server builds whichever
 * cards the account's permissions open (school, teaching, learner, any mix),
 * for any role, standard or custom. The detail pages keep their own endpoints.
 */

// A failure shows its fallback quickly: one retry for a network or server
// error, none for a refusal (4xx), which a retry would only repeat
const RETRY = (failures: number, error: Error) =>
  failures < 1 && !/^API Error 4\d\d/.test(error.message);
// The class under way, and the timetable's current period, move with the clock
const LIVE_REFRESH = 60_000;
// Moving between the dashboard and its pages within this reuses the summary
const SUMMARY_STALE_TIME = 30_000;

/**
 * The current time, refreshed every minute, so "next class" and today's date
 * move on while the dashboard stays open (past midnight, the summary follows
 * the new date).
 */
export function useNow(intervalMs = 60_000) {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
  return now;
}

/**
 * The signed-in account's dashboard summary for a day. wardId is a guardian's
 * chosen child (undefined: their first); the server ignores it for a student,
 * who always sees their own. Switching child keeps the last child's figures on
 * screen, dimmed, until the next child's arrive. Every signed-in account asks
 * (the response says whether its role opens any card). Teaching and learner
 * cards follow the clock, refreshing every minute while the tab is visible.
 */
export function useDashboardSummary(
  todayIso: string,
  wardId: number | undefined,
) {
  const { user, permissions } = useAuth();
  const live =
    hasCapability(permissions, "teaching") ||
    hasCapability(permissions, "attendanceSelf") ||
    hasCapability(permissions, "gradebookSelf") ||
    hasCapability(permissions, "syllabusSelf");
  return useQuery({
    queryKey: [
      ...DASHBOARD_SUMMARY_KEY,
      user.institution_id,
      user.id,
      // A changed role or grant is a different dashboard
      user.role_id,
      user.permissions.join(","),
      todayIso,
      wardId,
    ],
    queryFn: () =>
      api.getDashboardSummary({ date: todayIso, student_id: wardId }),
    enabled: Boolean(user.id),
    retry: RETRY,
    staleTime: SUMMARY_STALE_TIME,
    placeholderData: keepPreviousData,
    refetchInterval: live ? LIVE_REFRESH : false,
  });
}
export type SummaryQuery = UseQueryResult<DashboardSummary>;

/**
 * One card's figures, as the cards read a query. A card has data once the
 * summary does and carries its figures; it is pending while the summary
 * loads; and it has failed when there is nothing to show: the summary failed,
 * or it came back without this card (the API leaves a card it could not load
 * null). A refresh that fails keeps the figures already shown.
 */
export interface CardQuery<T> {
  data: T | undefined;
  isPending: boolean;
  isError: boolean;
  isPlaceholderData: boolean;
}

export function cardOf<T>(
  summary: SummaryQuery,
  pick: (s: DashboardSummary) => T | null | undefined,
): CardQuery<T> {
  const data =
    summary.data === undefined ? undefined : (pick(summary.data) ?? undefined);
  return {
    data,
    isPending: summary.isPending,
    isError:
      data === undefined && (summary.isError || summary.data !== undefined),
    isPlaceholderData: summary.isPlaceholderData,
  };
}

/** The school's day and standing: the cards the account's grants open. */
export function schoolCards(summary: SummaryQuery) {
  return {
    studentStats: cardOf(summary, (s) => s.school?.student_stats),
    staffStats: cardOf(summary, (s) => s.school?.staff_stats),
    attendanceStats: cardOf(summary, (s) => s.school?.attendance_stats),
    sections: cardOf(summary, (s) => s.school?.sections_summary),
    atRisk: cardOf(summary, (s) => s.school?.at_risk),
    report: cardOf(summary, (s) => s.school?.institutional_report),
    analytics: cardOf(summary, (s) => s.school?.institutional_analytics),
  };
}
export type SchoolCards = ReturnType<typeof schoolCards>;

/** Teaching: the account's own day, sections and assessments. */
export function teacherCards(summary: SummaryQuery) {
  return {
    activeSession: cardOf(summary, (s) => s.teacher?.active_session),
    myDay: cardOf(summary, (s) => s.teacher?.my_day_timetable),
    sections: cardOf(summary, (s) => s.teacher?.sections_summary),
    assessments: cardOf(summary, (s) => s.teacher?.assessments),
  };
}
export type TeacherCards = ReturnType<typeof teacherCards>;

/** One learner's (the account's own, or its ward's) attendance, results and day. */
export function learnerCards(summary: SummaryQuery) {
  return {
    attendance: cardOf(summary, (s) => s.learner?.attendance_summary),
    reportCard: cardOf(summary, (s) => s.learner?.report_card_summary),
    analytics: cardOf(summary, (s) => s.learner?.performance_summary),
    testFeed: cardOf(summary, (s) => s.learner?.test_feed_summary),
    myDay: cardOf(summary, (s) => s.learner?.my_day_timetable),
  };
}
export type LearnerCards = ReturnType<typeof learnerCards>;
