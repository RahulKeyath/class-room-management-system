import {
  BarChart3,
  CalendarDays,
  ClipboardCheck,
  ClipboardList,
  Coffee,
  GraduationCap,
  PlayCircle,
  Radio,
  Timer,
} from "lucide-react";

import type { AssessmentStatus } from "@/lib/api";
import { sectionLabel } from "@/modules/attendance/lib";
import { localTime, noClassesMessage, orderedSlots, plural } from "../lib";
import type { TeacherCards } from "../use-dashboard-data";
import { AssessmentAveragesChart } from "./dashboard-charts";
import {
  BentoCard,
  ChartSkeleton,
  EmptyFrame,
  KpiCard,
  Meter,
  QueryView,
  SectionAttendanceList,
  StatusPill,
  TimelineRow,
  type PillTone,
} from "./dashboard-primitives";

const STATUS: Record<AssessmentStatus, { label: string; tone: PillTone }> = {
  draft: { label: "Draft", tone: "neutral" },
  published: { label: "Published", tone: "info" },
  completed: { label: "Completed", tone: "success" },
};

/** Teachers: the class under way, today's timeline, registers and grading. */
export function TeacherDashboard({ q, now }: { q: TeacherCards; now: Date }) {
  const { activeSession, myDay, sections, assessments } = q;
  const clock = localTime(now);

  const day = myDay.data;
  const slots = day ? orderedSlots(day) : [];
  const nextSlot = day?.is_today
    ? slots.find((s) => s.start_time > clock)
    : undefined;
  const remaining = day?.is_today
    ? slots.filter((s) => s.end_time > clock).length
    : slots.length;

  const sectionRows = sections.data?.sections ?? [];
  const markedCount = sectionRows.filter((s) => s.is_marked).length;
  // The students of the sections they teach
  const myStudents = sectionRows.reduce((n, s) => n + s.total, 0);

  // Tallied by the API over every assessment of the term; the queue (work
  // still to do first) and the latest results arrive already cut to size
  const tally = assessments.data;
  const queue = tally?.queue ?? [];
  // Oldest of the latest results first, left to right
  const chartData = [...(tally?.recent_graded ?? [])].reverse().map((a) => ({
    id: a.id,
    label: a.course_code,
    title: a.title,
    course: a.course_name,
    className: sectionLabel(a.class_name, a.section_name),
    average: a.average_percentage as number,
    graded: a.graded_count,
    students: a.student_count,
  }));

  const session = activeSession.data;
  const live = session?.has_active_session === true;

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-3 sm:gap-4 lg:grid-cols-4">
        {/* The class under way, else the next one */}
        {live || activeSession.isPending ? (
          <KpiCard
            to="/attendance"
            icon={Radio}
            tone="success"
            label={live ? "Live Class" : "Live / Next Class"}
            loading={activeSession.isPending}
            value={
              <span title={session?.course_name ?? "Homeroom"}>
                {session?.course_name ?? "Homeroom"}
              </span>
            }
            pill={
              <StatusPill tone="live" pulse>
                Live
              </StatusPill>
            }
            sub={
              session && (
                <>
                  <span className="block truncate">
                    {session.class_name}
                    {session.start_time &&
                      ` · ${session.start_time}–${session.end_time}`}
                    {session.room_number && ` · Room ${session.room_number}`}
                  </span>
                  <span className="mt-1.5 inline-flex items-center gap-1 font-semibold text-emerald-700 dark:text-emerald-300">
                    <PlayCircle className="h-3.5 w-3.5" aria-hidden />
                    Mark attendance
                  </span>
                </>
              )
            }
          />
        ) : (
          <KpiCard
            to="/timetable"
            icon={Timer}
            tone="info"
            label={nextSlot ? "Next Class" : "Live / Next Class"}
            loading={myDay.isPending}
            // Without today's schedule there is no next class to name, whatever the session
            error={!live && myDay.isError}
            value={
              nextSlot ? (
                <span title={nextSlot.course_name}>{nextSlot.course_name}</span>
              ) : (
                <span className="text-lg">No active session</span>
              )
            }
            pill={
              nextSlot ? (
                <StatusPill tone="info" className="tabular-nums">
                  {nextSlot.start_time}
                </StatusPill>
              ) : undefined
            }
            sub={
              nextSlot
                ? `${sectionLabel(nextSlot.class_name, nextSlot.section_name)}${nextSlot.room_number ? ` · Room ${nextSlot.room_number}` : ""}`
                : day && slots.length > 0
                  ? "No more classes today"
                  : "Nothing scheduled right now"
            }
          />
        )}

        <KpiCard
          to="/timetable"
          icon={CalendarDays}
          tone="info"
          label="Classes Today"
          loading={myDay.isPending}
          error={myDay.isError}
          value={day ? slots.length : undefined}
          unit={day ? (slots.length === 1 ? "class" : "classes") : undefined}
          pill={
            day?.is_today && slots.length > 0 ? (
              <StatusPill tone="neutral" className="tabular-nums">
                {remaining > 0 ? `${remaining} left` : "All done"}
              </StatusPill>
            ) : undefined
          }
          sub={day && `${day.day_name} · ${day.term?.name ?? "No active term"}`}
        />

        <KpiCard
          to="/students"
          icon={GraduationCap}
          tone="violet"
          label="My Students"
          loading={sections.isPending}
          error={sections.isError}
          value={sections.data ? myStudents.toLocaleString() : undefined}
          sub={
            sections.data &&
            `Across ${plural(sectionRows.length, "section")} · ${markedCount}/${sectionRows.length} marked today`
          }
        />

        <KpiCard
          to="/results"
          icon={ClipboardList}
          tone="warning"
          label="Assessments & Grading"
          loading={assessments.isPending}
          error={assessments.isError}
          value={tally ? tally.open : undefined}
          unit={tally ? "to grade or publish" : undefined}
          sub={
            tally &&
            (tally.graded_average !== null
              ? `Avg ${tally.graded_average}% across ${plural(tally.graded, "graded assessment")}`
              : "No graded assessments yet this term")
          }
        />
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <BentoCard
          className="lg:col-span-7"
          icon={BarChart3}
          title="Recent Assessment Averages"
          description={
            tally
              ? `${tally.term.name} · class average of your latest graded assessments`
              : "Class average of your latest graded assessments"
          }
          to="/results"
          linkLabel="Gradebook"
          action={
            tally && tally.total > 0 ? (
              <span className="hidden items-center gap-1 sm:flex">
                {(["draft", "published", "completed"] as const).map((s) =>
                  tally[s] > 0 ? (
                    <StatusPill
                      key={s}
                      tone={STATUS[s].tone}
                      className="tabular-nums"
                    >
                      {tally[s]} {STATUS[s].label}
                    </StatusPill>
                  ) : null,
                )}
              </span>
            ) : undefined
          }
        >
          <QueryView
            query={assessments}
            what="your assessments"
            skeleton={<ChartSkeleton />}
          >
            {() =>
              chartData.length === 0 ? (
                <EmptyFrame icon={BarChart3} className="h-[260px]">
                  Class averages appear here once you enter marks for an
                  assessment.
                </EmptyFrame>
              ) : (
                <AssessmentAveragesChart data={chartData} />
              )
            }
          </QueryView>
        </BentoCard>

        <BentoCard
          className="lg:col-span-5"
          icon={CalendarDays}
          title="Today's Teaching Timeline"
          description={
            day
              ? `${day.day_name} · ${plural(slots.length, "class", "classes")}`
              : "Your periods today"
          }
          to="/timetable"
          linkLabel="Timetable"
        >
          <QueryView query={myDay} what="today's timetable">
            {(data) =>
              slots.length === 0 ? (
                <EmptyFrame icon={Coffee}>
                  {noClassesMessage(data, "your")}
                </EmptyFrame>
              ) : (
                <ol className="max-h-[360px] space-y-1.5 overflow-y-auto pr-1">
                  {slots.map((s) => (
                    <TimelineRow
                      key={s.id}
                      start={s.start_time}
                      end={s.end_time}
                      title={s.course_name}
                      subtitle={sectionLabel(s.class_name, s.section_name)}
                      room={s.room_number}
                      period={s.period_name}
                      active={
                        data.is_today && s.period_id === data.active_period_id
                      }
                      past={data.is_today && s.end_time <= clock}
                    />
                  ))}
                </ol>
              )
            }
          </QueryView>
        </BentoCard>
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <BentoCard
          className="lg:col-span-6"
          icon={ClipboardCheck}
          title="Section Attendance Today"
          description={
            sections.data
              ? `${markedCount} of ${plural(sectionRows.length, "section")} you teach marked`
              : "The sections you teach"
          }
          to="/attendance"
          linkLabel="Take attendance"
        >
          <QueryView query={sections} what="your sections' attendance">
            {(data) =>
              data.sections.length === 0 ? (
                <EmptyFrame icon={ClipboardCheck}>
                  You have no sections assigned in the current term.
                </EmptyFrame>
              ) : (
                <SectionAttendanceList
                  sections={data.sections}
                  className="max-h-[320px] overflow-y-auto pr-1"
                />
              )
            }
          </QueryView>
        </BentoCard>

        <BentoCard
          className="lg:col-span-6"
          icon={ClipboardList}
          title="Grading Queue"
          description="Assessments still to grade or publish come first"
          to="/results"
          linkLabel="Gradebook"
        >
          <QueryView query={assessments} what="your grading queue">
            {() =>
              queue.length === 0 ? (
                <EmptyFrame icon={ClipboardList}>
                  No assessments this term yet. Create one from the gradebook.
                </EmptyFrame>
              ) : (
                <ul className="space-y-3.5">
                  {queue.map((a) => {
                    const pct =
                      a.student_count > 0
                        ? (a.graded_count / a.student_count) * 100
                        : 0;
                    return (
                      <li key={a.id} className="space-y-1.5">
                        <div className="flex items-start justify-between gap-3">
                          <div className="min-w-0">
                            <p className="truncate text-sm font-medium">
                              {a.title}
                            </p>
                            <p className="truncate text-xs text-muted-foreground">
                              {a.course_code} ·{" "}
                              {sectionLabel(a.class_name, a.section_name)}
                            </p>
                          </div>
                          <div className="flex shrink-0 items-center gap-2">
                            <span className="text-xs text-muted-foreground tabular-nums">
                              {a.graded_count}/{a.student_count}
                            </span>
                            <StatusPill tone={STATUS[a.status].tone}>
                              {STATUS[a.status].label}
                            </StatusPill>
                          </div>
                        </div>
                        <Meter
                          value={pct}
                          tone={a.status === "completed" ? "success" : "series"}
                          label={`${a.title}: ${a.graded_count} of ${a.student_count} graded`}
                        />
                      </li>
                    );
                  })}
                </ul>
              )
            }
          </QueryView>
        </BentoCard>
      </div>
    </div>
  );
}
