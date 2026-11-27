import { useState } from "react";
import {
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  Circle,
  MessageSquareText,
  RotateCcw,
} from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import type { TopicProgress, UnitProgress } from "@/lib/api";
import { cn } from "@/lib/utils";
import {
  chapterStatus,
  filterUnits,
  formatDay,
  isOverdue,
  periodsLabel,
  progressLabel,
  todayISO,
  type TopicFilter,
} from "../lib";
import { CompletionBadge, ConfirmDialog, ProgressMeter } from "./progress-bits";

const MAX_REMARKS = 1000;

/** What a teacher (or administrator) may do from a checklist. */
export interface ChecklistActions {
  onToggleTopic: (topic: TopicProgress, done: boolean) => void;
  onSaveRemark: (topic: TopicProgress, remarks: string) => Promise<unknown>;
  onToggleUnit: (unit: UnitProgress, done: boolean) => Promise<unknown>;
  /** Topics and chapters with a change on its way. */
  busyTopics: ReadonlySet<number>;
  busyUnits: ReadonlySet<number>;
}

/**
 * A course's chapters, each with its topics and how far the section has got.
 * Read-only without actions; with them, topics are ticked off one by one,
 * annotated, or a whole chapter at once.
 */
export function ChapterChecklist({
  units,
  filter = "all",
  actions,
  sectionName,
}: {
  units: UnitProgress[];
  filter?: TopicFilter;
  actions?: ChecklistActions;
  /** "Grade 10 - A", for confirmations. */
  sectionName?: string;
}) {
  const today = todayISO();
  // Chapters keep their number whatever the filter hides
  const numbers = new Map(units.map((u, i) => [u.id, i + 1]));
  const shown = filterUnits(units, filter);

  if (units.length === 0) {
    return (
      <EmptyNote>
        No chapters have been published for this subject yet.
      </EmptyNote>
    );
  }
  if (shown.length === 0) {
    return (
      <EmptyNote>
        {filter === "completed"
          ? "No topics have been covered yet."
          : "Every topic has been covered."}
      </EmptyNote>
    );
  }
  return (
    <div className="space-y-3">
      {shown.map((unit) => (
        <ChapterCard
          key={unit.id}
          number={numbers.get(unit.id) ?? 0}
          unit={unit}
          full={units.find((u) => u.id === unit.id) ?? unit}
          today={today}
          actions={actions}
          sectionName={sectionName}
        />
      ))}
    </div>
  );
}

function EmptyNote({ children }: { children: string }) {
  return (
    <div className="rounded-xl border border-dashed border-border px-6 py-10 text-center text-sm text-muted-foreground">
      {children}
    </div>
  );
}

function ChapterCard({
  number,
  unit,
  full,
  today,
  actions,
  sectionName,
}: {
  number: number;
  /** The chapter with the topics the filter shows. */
  unit: UnitProgress;
  /** The whole chapter. */
  full: UnitProgress;
  today: string;
  actions?: ChecklistActions;
  sectionName?: string;
}) {
  const [confirming, setConfirming] = useState(false);
  const status = chapterStatus(full.progress);
  const complete = status === "complete";
  const busy = actions?.busyUnits.has(unit.id) ?? false;

  return (
    <Card className="border-border/60">
      <CardHeader className="pb-3">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="min-w-0">
            <p className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
              Chapter {number}
            </p>
            <CardTitle className="text-base">{unit.title}</CardTitle>
            {unit.description && (
              <CardDescription className="mt-0.5">
                {unit.description}
              </CardDescription>
            )}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">
            <CompletionBadge progress={full.progress} />
            {actions && status !== "empty" && (
              <Button
                variant="outline"
                size="sm"
                disabled={busy}
                onClick={() => setConfirming(true)}
                className="gap-1.5"
              >
                {complete ? (
                  <>
                    <RotateCcw className="h-3.5 w-3.5" />
                    Reopen chapter
                  </>
                ) : (
                  <>
                    <CheckCircle2 className="h-3.5 w-3.5" />
                    Mark chapter complete
                  </>
                )}
              </Button>
            )}
          </div>
        </div>
        {status !== "empty" && (
          <ProgressMeter
            progress={full.progress}
            label={unit.title}
            className="pt-2"
          />
        )}
      </CardHeader>
      {unit.topics.length > 0 && (
        <CardContent className="pt-0">
          <ul className="divide-y divide-border/60 rounded-lg border border-border/60">
            {unit.topics.map((topic) => (
              <TopicRow
                key={topic.id}
                topic={topic}
                today={today}
                actions={actions}
              />
            ))}
          </ul>
        </CardContent>
      )}
      {actions && (
        <ConfirmDialog
          open={confirming}
          onOpenChange={setConfirming}
          title={
            complete ? `Reopen “${unit.title}”?` : `Complete “${unit.title}”?`
          }
          description={
            complete ? (
              <p>
                Every topic of this chapter goes back to not covered
                {sectionName ? ` for ${sectionName}` : ""}. Teaching notes are
                kept.
              </p>
            ) : (
              <p>
                All {full.progress.total_topics} topics are marked covered
                {sectionName ? ` for ${sectionName}` : ""}, today. Topics
                already covered keep their dates. Now:{" "}
                {progressLabel(full.progress)}.
              </p>
            )
          }
          confirmLabel={complete ? "Reopen chapter" : "Mark complete"}
          isPending={busy}
          onConfirm={() => {
            void actions.onToggleUnit(full, !complete).then(
              () => setConfirming(false),
              () => setConfirming(false),
            );
          }}
        />
      )}
    </Card>
  );
}

function TopicRow({
  topic,
  today,
  actions,
}: {
  topic: TopicProgress;
  today: string;
  actions?: ChecklistActions;
}) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(topic.remarks);
  const [saving, setSaving] = useState(false);
  const busy = actions?.busyTopics.has(topic.id) ?? false;
  const overdue = isOverdue(topic, today);
  const checkboxId = `topic-${topic.id}`;

  const save = () => {
    if (!actions) return;
    setSaving(true);
    actions
      .onSaveRemark(topic, draft.trim())
      .then(() => setEditing(false))
      .catch(() => undefined)
      .finally(() => setSaving(false));
  };

  return (
    <li className="flex gap-3 px-3 py-2.5">
      <div className="pt-0.5">
        {actions ? (
          <Checkbox
            id={checkboxId}
            checked={topic.is_completed}
            disabled={busy}
            onCheckedChange={(v) => actions.onToggleTopic(topic, v === true)}
            aria-label={`${topic.title}: ${topic.is_completed ? "covered" : "not covered"}`}
          />
        ) : topic.is_completed ? (
          <CheckCircle2 className="h-4 w-4 text-success" aria-label="Covered" />
        ) : (
          <Circle
            className="h-4 w-4 text-muted-foreground"
            aria-label="Not covered yet"
          />
        )}
      </div>
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-start justify-between gap-x-3 gap-y-1">
          {actions ? (
            <label
              htmlFor={checkboxId}
              className={cn(
                "cursor-pointer text-sm font-medium",
                !topic.is_completed && "text-foreground/90",
              )}
            >
              {topic.title}
            </label>
          ) : (
            <span
              className={cn(
                "text-sm font-medium",
                !topic.is_completed && "text-muted-foreground",
              )}
            >
              {topic.title}
            </span>
          )}
          <Badge
            variant="outline"
            className="shrink-0 text-[11px] font-normal tabular-nums"
          >
            {periodsLabel(topic.estimated_periods)}
          </Badge>
        </div>
        {topic.description && (
          <p className="text-xs text-muted-foreground">{topic.description}</p>
        )}
        <p className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
          {topic.is_completed && topic.completed_at ? (
            <>
              <CheckCircle2 className="h-3 w-3 text-success" />
              Covered {formatDay(topic.completed_at)}
              {topic.completed_by_name && <> · {topic.completed_by_name}</>}
            </>
          ) : topic.target_date ? (
            <span
              className={cn(
                "inline-flex items-center gap-1",
                overdue &&
                  "font-medium text-warning-foreground dark:text-warning",
              )}
            >
              {overdue ? (
                <AlertTriangle className="h-3 w-3 text-warning" />
              ) : (
                <CalendarClock className="h-3 w-3" />
              )}
              {overdue ? "Past its target of" : "Target"}{" "}
              {formatDay(topic.target_date)}
            </span>
          ) : (
            <span>Not covered yet</span>
          )}
        </p>
        {editing ? (
          <div className="space-y-2 pt-1">
            <Textarea
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              maxLength={MAX_REMARKS}
              rows={2}
              placeholder="e.g. Covered examples 1–5; revision pending"
              aria-label={`Teaching note for ${topic.title}`}
              autoFocus
            />
            <div className="flex items-center justify-between gap-2">
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {draft.length}/{MAX_REMARKS}
              </span>
              <div className="flex gap-2">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={saving}
                  onClick={() => {
                    setDraft(topic.remarks);
                    setEditing(false);
                  }}
                >
                  Cancel
                </Button>
                <Button size="sm" disabled={saving} onClick={save}>
                  {saving ? "Saving…" : "Save note"}
                </Button>
              </div>
            </div>
          </div>
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            {topic.remarks && (
              <p className="flex items-start gap-1.5 text-xs italic text-foreground/80">
                <MessageSquareText className="mt-0.5 h-3 w-3 shrink-0 not-italic text-muted-foreground" />
                “{topic.remarks}”
              </p>
            )}
            {actions && (
              <Button
                variant="link"
                size="sm"
                className="h-auto p-0 text-xs"
                onClick={() => {
                  setDraft(topic.remarks);
                  setEditing(true);
                }}
              >
                {topic.remarks ? "Edit note" : "Add note"}
              </Button>
            )}
          </div>
        )}
      </div>
    </li>
  );
}
