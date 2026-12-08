import { useMemo, useState } from "react";
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { Loader2, Search, X } from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import {
  ANNOUNCEMENT_CATEGORIES,
  ANNOUNCEMENT_PRIORITIES,
  api,
  apiErrorMessage,
  type AnnouncementCategory,
  type AnnouncementInput,
  type AnnouncementItem,
  type AnnouncementPriority,
  type AudienceType,
  type RecipientGroup,
  type TargetOption,
  type TargetType,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { useDebouncedValue } from "@/modules/students/lib";
import {
  AUDIENCE_LABELS,
  CATEGORY_LABELS,
  NOTIFICATIONS_KEY,
  PRIORITY_LABELS,
  RECIPIENTS_FOR,
  RECIPIENT_LABELS,
  broadcastKeys,
  fromLocalInput,
  toLocalInput,
} from "../lib";

export const MAX_TITLE = 160;
export const MAX_BODY = 8000;
export const MAX_TARGETS = 50;

/** The audiences offered, by what the account may address. */
const MANAGER_AUDIENCES: { value: AudienceType; label: string }[] = [
  { value: "school", label: AUDIENCE_LABELS.school },
  { value: "grades", label: AUDIENCE_LABELS.grades },
  { value: "sections", label: AUDIENCE_LABELS.sections },
  { value: "roles", label: AUDIENCE_LABELS.roles },
  { value: "individuals", label: AUDIENCE_LABELS.individuals },
];
const SENDER_AUDIENCES: { value: AudienceType; label: string }[] = [
  { value: "sections", label: "My sections" },
  { value: "individuals", label: "My students" },
];

/** What each audience's selectors name. */
const TARGET_TYPES: Record<AudienceType, TargetType[]> = {
  school: [],
  roles: ["role"],
  grades: ["grade"],
  sections: ["section"],
  individuals: ["student", "user"],
};

const key = (t: Pick<TargetOption, "type" | "id">) => `${t.type}:${t.id}`;

/** Whether an instant is still to come. */
const future = (iso: string | null | undefined) =>
  Boolean(iso && Date.parse(iso) > Date.now());

/**
 * Writes a broadcast, or edits one. With announcements.manage it reaches any
 * audience, pins and schedules; with announcements.send alone it offers only
 * the sections and students the account teaches (the API holds it to that
 * regardless).
 */
export function AnnouncementComposer({
  editing,
  canManage,
  onClose,
}: {
  /** The broadcast being edited; null writes a new one */
  editing: AnnouncementItem | null;
  canManage: boolean;
  onClose: () => void;
}) {
  const { user } = useAuth();
  const client = useQueryClient();
  const audiences = canManage ? MANAGER_AUDIENCES : SENDER_AUDIENCES;
  const live =
    editing !== null &&
    (editing.state === "published" || editing.state === "expired");

  const [title, setTitle] = useState(editing?.title ?? "");
  const [body, setBody] = useState(editing?.body ?? "");
  const [category, setCategory] = useState<AnnouncementCategory>(
    editing?.category ?? "general",
  );
  const [priority, setPriority] = useState<AnnouncementPriority>(
    editing?.priority ?? "normal",
  );
  const [audience, setAudience] = useState<AudienceType>(
    editing?.audience_type ?? audiences[0].value,
  );
  const [recipients, setRecipients] = useState<RecipientGroup>(
    editing?.recipient_group ?? RECIPIENTS_FOR[audiences[0].value][0],
  );
  const [selected, setSelected] = useState<TargetOption[]>(
    (editing?.targets ?? []).map((t) => ({
      type: t.type,
      id: t.id,
      label: t.label || `#${t.id}`,
      detail: "",
    })),
  );
  const [pinned, setPinned] = useState(editing?.pinned ?? false);
  const [publishAt, setPublishAt] = useState(
    future(editing?.publish_at) ? toLocalInput(editing?.publish_at) : "",
  );
  const [expiresAt, setExpiresAt] = useState(toLocalInput(editing?.expires_at));
  const [search, setSearch] = useState("");
  const q = useDebouncedValue(search.trim(), 300);
  const [error, setError] = useState<string | null>(null);

  const recipientOptions = RECIPIENTS_FOR[audience].filter(
    (r) => canManage || r !== "all",
  );

  const peopleQuery = audience === "individuals" && q.length >= 2 ? q : "";
  const targets = useQuery({
    queryKey: broadcastKeys.targets(user.institution_id, peopleQuery),
    queryFn: () => api.getAnnouncementTargets(peopleQuery),
    enabled: audience !== "school",
    placeholderData: keepPreviousData,
    staleTime: 60_000,
  });

  const options: TargetOption[] = useMemo(() => {
    const c = targets.data;
    if (!c) return [];
    switch (audience) {
      case "grades":
        return c.grades;
      case "sections":
        return c.sections;
      case "roles":
        return c.roles;
      case "individuals":
        return [...c.students, ...(canManage ? c.users : [])];
      default:
        return [];
    }
  }, [targets.data, audience, canManage]);

  const chosen = new Set(selected.map(key));
  const toggle = (opt: TargetOption) =>
    setSelected((prev) =>
      prev.some((p) => key(p) === key(opt))
        ? prev.filter((p) => key(p) !== key(opt))
        : prev.length >= MAX_TARGETS
          ? prev
          : [...prev, opt],
    );

  const chooseAudience = (next: AudienceType) => {
    if (next === audience) return;
    setAudience(next);
    setSelected([]);
    setSearch("");
    const allowed = RECIPIENTS_FOR[next].filter(
      (r) => canManage || r !== "all",
    );
    if (!allowed.includes(recipients)) setRecipients(allowed[0]);
  };

  const save = useMutation({
    mutationFn: (input: AnnouncementInput) =>
      editing
        ? api.updateBroadcast(editing.id, input)
        : api.createBroadcast(input),
    onSuccess: (item) => {
      toast.success(
        item.state === "draft"
          ? "Draft saved"
          : item.state === "scheduled"
            ? "Announcement scheduled"
            : editing
              ? "Announcement updated"
              : "Announcement published",
      );
      void client.invalidateQueries({ queryKey: broadcastKeys.all });
      void client.invalidateQueries({ queryKey: NOTIFICATIONS_KEY });
      onClose();
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });

  const submit = (status: "draft" | "published") => {
    setError(null);
    const types = TARGET_TYPES[audience];
    const picked = selected.filter((t) => types.includes(t.type));
    const publish = canManage
      ? fromLocalInput(publishAt)
      : future(editing?.publish_at)
        ? editing?.publish_at
        : undefined;
    const expires = canManage
      ? fromLocalInput(expiresAt)
      : future(editing?.expires_at)
        ? (editing?.expires_at ?? undefined)
        : undefined;
    if (!title.trim()) return setError("Give the announcement a title.");
    if (!body.trim()) return setError("Write the announcement's message.");
    if (audience !== "school" && picked.length === 0)
      return setError("Choose who it is for.");
    if (expires) {
      const start = publish ? Date.parse(publish) : Date.now();
      if (Date.parse(expires) <= Math.max(start, Date.now()))
        return setError(
          "The expiry must be in the future, after it is published.",
        );
    }
    save.mutate({
      title: title.trim(),
      body: body.trim(),
      category,
      priority,
      audience_type: audience,
      recipient_group: recipients,
      targets: picked.map((t) => ({ type: t.type, id: t.id })),
      pinned: canManage ? pinned : (editing?.pinned ?? false),
      status,
      publish_at: live ? undefined : publish,
      expires_at: expires,
    });
  };

  const scheduled = !live && future(fromLocalInput(publishAt));
  const primaryLabel = live
    ? "Save changes"
    : scheduled
      ? "Schedule"
      : "Publish now";

  return (
    <Dialog open onOpenChange={(o) => !o && !save.isPending && onClose()}>
      <DialogContent className="max-h-[92vh] w-[calc(100vw-2rem)] max-w-2xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>
            {editing ? "Edit announcement" : "New announcement"}
          </DialogTitle>
          <DialogDescription>
            {canManage
              ? "Reach the whole school, grades, sections, roles or specific people."
              : "Reach the sections you teach, or individual students and their families."}
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-5">
          <div className="space-y-1.5">
            <div className="flex items-baseline justify-between">
              <Label htmlFor="announcement-title">Title</Label>
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {title.length}/{MAX_TITLE}
              </span>
            </div>
            <Input
              id="announcement-title"
              value={title}
              maxLength={MAX_TITLE}
              onChange={(e) => setTitle(e.target.value.replace(/[\r\n]/g, " "))}
              placeholder="e.g. Sports day moves to Friday"
            />
          </div>
          <div className="space-y-1.5">
            <div className="flex items-baseline justify-between">
              <Label htmlFor="announcement-body">Message</Label>
              <span className="text-[11px] text-muted-foreground tabular-nums">
                {body.length}/{MAX_BODY}
              </span>
            </div>
            <Textarea
              id="announcement-body"
              value={body}
              maxLength={MAX_BODY}
              rows={6}
              onChange={(e) => setBody(e.target.value)}
              placeholder="Plain text; line breaks are kept."
            />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label>Category</Label>
              <Select
                value={category}
                onValueChange={(v) => setCategory(v as AnnouncementCategory)}
              >
                <SelectTrigger aria-label="Category">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ANNOUNCEMENT_CATEGORIES.map((c) => (
                    <SelectItem key={c} value={c}>
                      {CATEGORY_LABELS[c]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label>Priority</Label>
              <Select
                value={priority}
                onValueChange={(v) => setPriority(v as AnnouncementPriority)}
              >
                <SelectTrigger aria-label="Priority">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {ANNOUNCEMENT_PRIORITIES.map((p) => (
                    <SelectItem key={p} value={p}>
                      {PRIORITY_LABELS[p]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Audience</legend>
            <div
              role="radiogroup"
              aria-label="Audience"
              className="flex flex-wrap gap-1.5"
            >
              {audiences.map((a) => (
                <button
                  key={a.value}
                  type="button"
                  role="radio"
                  aria-checked={audience === a.value}
                  onClick={() => chooseAudience(a.value)}
                  className={cn(
                    "rounded-full border px-3 py-1.5 text-sm transition-colors",
                    audience === a.value
                      ? "border-primary bg-primary text-primary-foreground"
                      : "hover:bg-muted",
                  )}
                >
                  {a.label}
                </button>
              ))}
            </div>
          </fieldset>

          {recipientOptions.length > 1 && (
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">Recipient group</legend>
              <div
                role="radiogroup"
                aria-label="Recipient group"
                className="flex flex-wrap gap-1.5"
              >
                {recipientOptions.map((r) => (
                  <button
                    key={r}
                    type="button"
                    role="radio"
                    aria-checked={recipients === r}
                    onClick={() => setRecipients(r)}
                    className={cn(
                      "rounded-full border px-3 py-1.5 text-sm transition-colors",
                      recipients === r
                        ? "border-foreground/70 bg-foreground/5 font-medium"
                        : "text-muted-foreground hover:bg-muted",
                    )}
                  >
                    {RECIPIENT_LABELS[r]}
                  </button>
                ))}
              </div>
            </fieldset>
          )}

          {audience !== "school" && (
            <div className="space-y-2">
              <div className="flex items-baseline justify-between">
                <p className="text-sm font-medium">
                  {audience === "individuals" ? "People" : "Send to"}
                </p>
                <span className="text-[11px] text-muted-foreground">
                  {selected.length}/{MAX_TARGETS} chosen
                </span>
              </div>
              {selected.length > 0 && (
                <div className="flex flex-wrap gap-1.5">
                  {selected.map((t) => (
                    <Badge
                      key={key(t)}
                      variant="secondary"
                      className="gap-1 pr-1 font-normal"
                    >
                      {t.label}
                      <button
                        type="button"
                        className="rounded-sm p-0.5 hover:bg-muted-foreground/20"
                        aria-label={`Remove ${t.label}`}
                        onClick={() => toggle(t)}
                      >
                        <X className="h-3 w-3" />
                      </button>
                    </Badge>
                  ))}
                </div>
              )}
              {audience === "individuals" && (
                <div className="relative">
                  <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={search}
                    onChange={(e) => setSearch(e.target.value)}
                    placeholder={
                      canManage
                        ? "Search students or staff by name"
                        : "Search your students by name"
                    }
                    aria-label="Search people"
                    className="pl-9"
                  />
                </div>
              )}
              <div className="max-h-56 overflow-y-auto rounded-xl border p-1">
                {targets.isPending ? (
                  <p className="flex items-center gap-2 px-3 py-4 text-sm text-muted-foreground">
                    <Loader2 className="h-4 w-4 animate-spin" /> Loading…
                  </p>
                ) : targets.isError ? (
                  <p className="px-3 py-4 text-sm text-destructive">
                    {apiErrorMessage(targets.error)}
                  </p>
                ) : options.length === 0 ? (
                  <p className="px-3 py-4 text-sm text-muted-foreground">
                    {audience === "individuals"
                      ? q.length < 2
                        ? "Type two or more letters to find people."
                        : "No one matches."
                      : audience === "sections" && !canManage
                        ? "You do not teach any active sections."
                        : "Nothing to choose from."}
                  </p>
                ) : (
                  options.map((opt) => (
                    <label
                      key={key(opt)}
                      className="flex cursor-pointer items-center gap-3 rounded-lg px-3 py-2 hover:bg-muted/60"
                    >
                      <Checkbox
                        checked={chosen.has(key(opt))}
                        onCheckedChange={() => toggle(opt)}
                        aria-label={opt.label}
                      />
                      <span className="min-w-0">
                        <span className="block truncate text-sm">
                          {opt.label}
                        </span>
                        {opt.detail && (
                          <span className="block truncate text-[11px] text-muted-foreground">
                            {opt.type === "user" ? "Staff · " : ""}
                            {opt.detail}
                          </span>
                        )}
                      </span>
                    </label>
                  ))
                )}
              </div>
            </div>
          )}

          {canManage && (
            <div className="space-y-4 rounded-xl border bg-muted/20 p-4">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <Label htmlFor="announcement-pin">Pin to the top</Label>
                  <p className="text-xs text-muted-foreground">
                    Pinned announcements lead every recipient's feed.
                  </p>
                </div>
                <Switch
                  id="announcement-pin"
                  checked={pinned}
                  onCheckedChange={setPinned}
                />
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="announcement-publish">Publish at</Label>
                  <Input
                    id="announcement-publish"
                    type="datetime-local"
                    value={publishAt}
                    disabled={live}
                    onChange={(e) => setPublishAt(e.target.value)}
                  />
                  <p className="text-[11px] text-muted-foreground">
                    {live
                      ? "Already live; its publish time stays."
                      : "Leave empty to publish now."}
                  </p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="announcement-expires">Expires at</Label>
                  <Input
                    id="announcement-expires"
                    type="datetime-local"
                    value={expiresAt}
                    onChange={(e) => setExpiresAt(e.target.value)}
                  />
                  <p className="text-[11px] text-muted-foreground">
                    It leaves feeds then. Optional.
                  </p>
                </div>
              </div>
            </div>
          )}

          {error && (
            <Alert variant="destructive">
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </div>

        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="ghost" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          {!live && (
            <Button
              variant="outline"
              onClick={() => submit("draft")}
              disabled={save.isPending}
            >
              Save draft
            </Button>
          )}
          <Button onClick={() => submit("published")} disabled={save.isPending}>
            {save.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            {primaryLabel}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
