import type { ReactNode } from "react";
import { ArrowRight, Filter, Minus, Plus } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { AuditLogItem } from "@/lib/api";
import { roleLabel } from "@/lib/role-label";
import { cn } from "@/lib/utils";
import {
  CATEGORY_LABELS,
  OUTCOME_CLASSES,
  OUTCOME_LABELS,
  SEVERITY_CLASSES,
  SEVERITY_LABELS,
  fieldLabel,
  localTime,
  resourceLabel,
  showValue,
  viewChange,
} from "../lib";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-2">
      <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
        {title}
      </h3>
      {children}
    </section>
  );
}

function Field({
  label,
  children,
  mono,
}: {
  label: string;
  children: ReactNode;
  mono?: boolean;
}) {
  return (
    <div className="grid grid-cols-[7.5rem_1fr] gap-2 text-sm">
      <dt className="text-muted-foreground">{label}</dt>
      <dd
        className={cn(
          "min-w-0 break-words text-foreground",
          mono && "font-mono text-xs leading-5",
        )}
      >
        {children}
      </dd>
    </div>
  );
}

function Chip({
  tone,
  children,
}: {
  tone: "add" | "remove";
  children: string;
}) {
  const Icon = tone === "add" ? Plus : Minus;
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-xs",
        tone === "add"
          ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-300"
          : "border-rose-500/30 bg-rose-500/10 text-rose-800 line-through decoration-rose-500/60 dark:text-rose-300",
      )}
    >
      <Icon className="h-3 w-3 shrink-0" aria-hidden />
      {children}
    </span>
  );
}

/** An event's changes, field by field: from → to, or what a set gained and lost. */
export function ChangesView({ changes }: { changes: Record<string, unknown> }) {
  const fields = Object.entries(changes);
  if (fields.length === 0)
    return (
      <p className="text-sm text-muted-foreground">
        No field changes recorded.
      </p>
    );
  return (
    <ul className="divide-y divide-border/70 rounded-xl border border-border/80">
      {fields.map(([field, value]) => {
        const view = viewChange(value);
        return (
          <li key={field} className="space-y-1.5 p-3" data-field={field}>
            <p className="text-xs font-medium text-foreground">
              {fieldLabel(field)}
            </p>
            {view.kind === "scalar" && (
              <div className="flex flex-wrap items-center gap-2 text-sm">
                <span className="rounded-md bg-rose-500/10 px-1.5 py-0.5 font-mono text-xs text-rose-800 line-through decoration-rose-500/60 dark:text-rose-300">
                  {showValue(view.from)}
                </span>
                <ArrowRight
                  className="h-3.5 w-3.5 text-muted-foreground"
                  aria-label="changed to"
                />
                <span className="rounded-md bg-emerald-500/10 px-1.5 py-0.5 font-mono text-xs text-emerald-800 dark:text-emerald-300">
                  {showValue(view.to)}
                </span>
              </div>
            )}
            {view.kind === "set" && (
              <div className="flex flex-wrap gap-1.5">
                {view.added.map((v) => (
                  <Chip key={`+${showValue(v)}`} tone="add">
                    {showValue(v)}
                  </Chip>
                ))}
                {view.removed.map((v) => (
                  <Chip key={`-${showValue(v)}`} tone="remove">
                    {showValue(v)}
                  </Chip>
                ))}
              </div>
            )}
            {view.kind === "changed" && (
              <p className="text-xs italic text-muted-foreground">
                Changed (values are not kept in the trail)
              </p>
            )}
            {view.kind === "truncated" && (
              <p className="text-xs italic text-muted-foreground">
                Too large to keep
                {view.items !== undefined ? ` · ${view.items} items` : ""}
                {view.bytes !== undefined ? ` · ${view.bytes} bytes` : ""}
              </p>
            )}
            {view.kind === "value" && (
              <p className="break-words font-mono text-xs">
                {showValue(view.value)}
              </p>
            )}
          </li>
        );
      })}
    </ul>
  );
}

interface AuditEventSheetProps {
  event: AuditLogItem | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onFilterActor: (event: AuditLogItem) => void;
  onFilterResource: (event: AuditLogItem) => void;
  onFilterRequest: (event: AuditLogItem) => void;
}

/** One event, in full: who, what, from where, and what moved. */
export function AuditEventSheet({
  event,
  open,
  onOpenChange,
  onFilterActor,
  onFilterResource,
  onFilterRequest,
}: AuditEventSheetProps) {
  const metadata = event ? Object.entries(event.metadata) : [];
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-xl">
        {event && (
          <div className="space-y-6">
            <SheetHeader className="space-y-2 text-left">
              <div className="flex flex-wrap gap-1.5">
                <Badge
                  variant="outline"
                  className={OUTCOME_CLASSES[event.outcome]}
                >
                  {OUTCOME_LABELS[event.outcome]}
                </Badge>
                <Badge
                  variant="outline"
                  className={SEVERITY_CLASSES[event.severity]}
                >
                  {SEVERITY_LABELS[event.severity]}
                </Badge>
                <Badge variant="secondary" className="font-normal">
                  {CATEGORY_LABELS[event.category] ?? event.category}
                </Badge>
              </div>
              <SheetTitle className="text-lg leading-snug">
                {event.summary}
              </SheetTitle>
              <SheetDescription className="font-mono text-xs">
                {event.action}
              </SheetDescription>
            </SheetHeader>

            <Section title="Event">
              <dl className="space-y-1.5">
                <Field label="Event ID" mono>
                  {event.id}
                </Field>
                <Field label="Local time">{localTime(event.created_at)}</Field>
                <Field label="UTC" mono>
                  {event.created_at}
                </Field>
              </dl>
            </Section>

            <Section title="Actor">
              <dl className="space-y-1.5">
                <Field label="Name">
                  {event.actor_name ||
                    (event.actor_user_id === null
                      ? "No account"
                      : `Account #${event.actor_user_id}`)}
                </Field>
                {event.actor_email && (
                  <Field label="Email">{event.actor_email}</Field>
                )}
                {event.actor_identifier &&
                  event.actor_identifier !== event.actor_email && (
                    <Field label="Identifier">{event.actor_identifier}</Field>
                  )}
                {event.actor_role_slug && (
                  <Field label="Role">{roleLabel(event.actor_role_slug)}</Field>
                )}
              </dl>
              {event.actor_user_id !== null && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => onFilterActor(event)}
                >
                  <Filter className="h-3.5 w-3.5" />
                  This actor's events
                </Button>
              )}
            </Section>

            {(event.resource_type || event.resource_label) && (
              <Section title="Target">
                <dl className="space-y-1.5">
                  <Field label="Type">
                    {resourceLabel(event.resource_type)}
                  </Field>
                  {event.resource_label && (
                    <Field label="Name">{event.resource_label}</Field>
                  )}
                  {event.resource_id && (
                    <Field label="ID" mono>
                      {event.resource_id}
                    </Field>
                  )}
                </dl>
                {event.resource_id && (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => onFilterResource(event)}
                  >
                    <Filter className="h-3.5 w-3.5" />
                    This target's history
                  </Button>
                )}
              </Section>
            )}

            <Section title="Changes">
              <ChangesView changes={event.changes} />
            </Section>

            {metadata.length > 0 && (
              <Section title="Details">
                <dl className="space-y-1.5 rounded-xl border border-border/80 p-3">
                  {metadata.map(([key, value]) => (
                    <Field key={key} label={fieldLabel(key)} mono>
                      {showValue(value)}
                    </Field>
                  ))}
                </dl>
              </Section>
            )}

            <Section title="Request">
              <dl className="space-y-1.5">
                <Field label="Request ID" mono>
                  {event.request_id || "—"}
                </Field>
                <Field label="IP address" mono>
                  {event.ip_address || "—"}
                </Field>
                <Field label="User agent">
                  <span className="text-xs">{event.user_agent || "—"}</span>
                </Field>
              </dl>
              {event.request_id && (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => onFilterRequest(event)}
                >
                  <Filter className="h-3.5 w-3.5" />
                  Everything in this request
                </Button>
              )}
            </Section>
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}
