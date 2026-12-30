import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Loader2, Pencil, Plus, Save } from "lucide-react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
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
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  api,
  apiErrorMessage,
  type LeaveType,
  type StaffAttendancePolicy,
  type StaffAttendancePolicyInput,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import {
  MAX_LEAVE_TYPE_NAME_LENGTH,
  STAFF_ATTENDANCE_KEY,
  WEEKDAYS,
  formatDays,
  formatTimeOfDay,
  leaveTypeError,
  leaveTypeForm,
  policyError,
  staffAttendanceKeys,
  type LeaveTypeForm,
} from "./lib";
import { LoadError } from "./parts";

/**
 * The institution's attendance policy and leave types (manage). The policy
 * decides working days, lateness and half days, and whether staff check
 * themselves in; leave types set yearly allowances. A leave type in use is
 * archived, never deleted, so past leave keeps its name.
 */
export function PolicySettingsPanel() {
  const { user } = useAuth();
  const policy = useQuery({
    queryKey: staffAttendanceKeys.policy(user.institution_id),
    queryFn: () => api.getStaffAttendancePolicy(),
    retry: false,
  });
  return (
    <div className="space-y-8">
      <section aria-label="Attendance policy" className="space-y-3">
        <h2 className="text-lg font-semibold">Attendance policy</h2>
        {policy.isError ? (
          <LoadError
            title="The policy could not be loaded"
            error={policy.error}
            onRetry={() => void policy.refetch()}
          />
        ) : !policy.data ? (
          <Skeleton className="h-56 w-full rounded-2xl" />
        ) : (
          <PolicyForm
            key={policy.data.updated_at ?? "default"}
            policy={policy.data}
          />
        )}
      </section>
      <LeaveTypes />
    </div>
  );
}

function PolicyForm({ policy }: { policy: StaffAttendancePolicy }) {
  const queryClient = useQueryClient();
  const [form, setForm] = useState<StaffAttendancePolicyInput>({
    work_days: policy.work_days,
    work_start_time: formatTimeOfDay(policy.work_start_time),
    late_grace_minutes: policy.late_grace_minutes,
    half_day_minutes: policy.half_day_minutes,
    allow_self_checkin: policy.allow_self_checkin,
  });
  const [touched, setTouched] = useState(false);
  const problem = policyError(form);
  const save = useMutation({
    mutationFn: () => api.updateStaffAttendancePolicy(form),
    onSuccess: () => {
      toast.success("Attendance policy saved.");
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });
  const toggleDay = (day: number) =>
    setForm((f) => ({
      ...f,
      work_days: f.work_days.includes(day)
        ? f.work_days.filter((d) => d !== day)
        : [...f.work_days, day].sort((a, b) => a - b),
    }));
  const minutes = (v: string) => (v.trim() === "" ? NaN : Number(v));

  return (
    <form
      className="space-y-5 rounded-2xl border bg-card p-5"
      onSubmit={(e) => {
        e.preventDefault();
        setTouched(true);
        if (!problem) save.mutate();
      }}
    >
      {policy.is_default && (
        <p className="text-xs text-muted-foreground">
          These are the defaults; nobody has changed them yet.
        </p>
      )}
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">Working days</legend>
        <div className="flex flex-wrap gap-1.5">
          {WEEKDAYS.map((w) => {
            const on = form.work_days.includes(w.day);
            return (
              <button
                key={w.day}
                type="button"
                aria-pressed={on}
                onClick={() => toggleDay(w.day)}
                className={cn(
                  "h-9 w-12 rounded-lg border text-sm font-medium transition-colors",
                  on
                    ? "border-primary bg-primary text-primary-foreground"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {w.short}
              </button>
            );
          })}
        </div>
      </fieldset>
      <div className="grid gap-4 sm:grid-cols-3">
        <div className="space-y-1.5">
          <Label htmlFor="policy-start">Day starts at</Label>
          <Input
            id="policy-start"
            type="time"
            value={form.work_start_time}
            onChange={(e) =>
              setForm((f) => ({ ...f, work_start_time: e.target.value }))
            }
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="policy-grace">Late after (minutes' grace)</Label>
          <Input
            id="policy-grace"
            type="number"
            min={0}
            max={240}
            value={
              Number.isNaN(form.late_grace_minutes)
                ? ""
                : form.late_grace_minutes
            }
            onChange={(e) =>
              setForm((f) => ({
                ...f,
                late_grace_minutes: minutes(e.target.value),
              }))
            }
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="policy-half">Half day below (minutes worked)</Label>
          <Input
            id="policy-half"
            type="number"
            min={30}
            max={720}
            value={
              Number.isNaN(form.half_day_minutes) ? "" : form.half_day_minutes
            }
            onChange={(e) =>
              setForm((f) => ({
                ...f,
                half_day_minutes: minutes(e.target.value),
              }))
            }
          />
        </div>
      </div>
      <div className="flex items-start gap-3">
        <Switch
          id="policy-self"
          checked={form.allow_self_checkin}
          onCheckedChange={(v) =>
            setForm((f) => ({ ...f, allow_self_checkin: v }))
          }
        />
        <div>
          <Label htmlFor="policy-self">Staff check themselves in and out</Label>
          <p className="text-xs text-muted-foreground">
            Off: the register is marked by the office only.
          </p>
        </div>
      </div>
      {touched && problem && (
        <p role="alert" className="text-sm text-destructive">
          {problem}
        </p>
      )}
      <div className="flex justify-end">
        <Button type="submit" className="gap-1.5" disabled={save.isPending}>
          {save.isPending ? (
            <Loader2 className="h-4 w-4 animate-spin" />
          ) : (
            <Save className="h-4 w-4" />
          )}
          Save policy
        </Button>
      </div>
    </form>
  );
}

function LeaveTypes() {
  const { user } = useAuth();
  const [editing, setEditing] = useState<{ type: LeaveType | null } | null>(
    null,
  );
  const types = useQuery({
    queryKey: staffAttendanceKeys.leaveTypes(user.institution_id, true),
    queryFn: () => api.getLeaveTypes(true),
    retry: false,
  });
  return (
    <section aria-label="Leave types" className="space-y-3">
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-lg font-semibold">Leave types</h2>
        <Button
          variant="outline"
          className="gap-1.5"
          onClick={() => setEditing({ type: null })}
        >
          <Plus className="h-4 w-4" /> New leave type
        </Button>
      </div>
      {types.isError ? (
        <LoadError
          title="Leave types could not be loaded"
          error={types.error}
          onRetry={() => void types.refetch()}
        />
      ) : !types.data ? (
        <Skeleton className="h-40 w-full rounded-2xl" />
      ) : (
        <div className="overflow-x-auto rounded-2xl border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Allowance a year</TableHead>
                <TableHead>Paid</TableHead>
                <TableHead>Reason</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="w-12" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {types.data.items.map((t) => (
                <TableRow key={t.id} data-testid={`leave-type-${t.code}`}>
                  <TableCell>
                    <p className="font-medium">{t.name}</p>
                    <p className="font-mono text-xs text-muted-foreground">
                      {t.code}
                    </p>
                  </TableCell>
                  <TableCell>
                    {t.annual_quota === 0
                      ? "No limit"
                      : formatDays(t.annual_quota)}
                  </TableCell>
                  <TableCell>{t.is_paid ? "Paid" : "Unpaid"}</TableCell>
                  <TableCell>
                    {t.requires_reason ? "Required" : "Optional"}
                  </TableCell>
                  <TableCell>
                    <Badge
                      variant={t.status === "active" ? "secondary" : "outline"}
                    >
                      {t.status === "active" ? "Active" : "Archived"}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <Button
                      size="icon"
                      variant="ghost"
                      aria-label={`Edit ${t.name}`}
                      onClick={() => setEditing({ type: t })}
                    >
                      <Pencil className="h-4 w-4" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      {editing && (
        <LeaveTypeDialog
          key={editing.type?.id ?? "new"}
          type={editing.type}
          onClose={() => setEditing(null)}
        />
      )}
    </section>
  );
}

function LeaveTypeDialog({
  type,
  onClose,
}: {
  type: LeaveType | null;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const creating = type === null;
  const [form, setForm] = useState<LeaveTypeForm>(() =>
    leaveTypeForm(type ?? undefined),
  );
  const [touched, setTouched] = useState(false);
  const problem = leaveTypeError(form, creating);
  const save = useMutation({
    mutationFn: () => {
      const input = {
        name: form.name.trim(),
        annual_quota: Number(form.annual_quota),
        is_paid: form.is_paid,
        requires_reason: form.requires_reason,
      };
      return creating
        ? api.createLeaveType({ ...input, code: form.code.trim() })
        : api.updateLeaveType(type.id, { ...input, status: form.status });
    },
    onSuccess: (saved) => {
      toast.success(`${saved.name} saved.`);
      void queryClient.invalidateQueries({ queryKey: STAFF_ATTENDANCE_KEY });
      onClose();
    },
    onError: (err) => toast.error(apiErrorMessage(err)),
  });
  const set = (patch: Partial<LeaveTypeForm>) =>
    setForm((f) => ({ ...f, ...patch }));

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {creating ? "New leave type" : `Edit ${type.name}`}
          </DialogTitle>
          <DialogDescription>
            The allowance is in working days a year, in half days; 0 sets no
            limit.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            setTouched(true);
            if (!problem) save.mutate();
          }}
        >
          {creating && (
            <div className="space-y-1.5">
              <Label htmlFor="lt-code">Code</Label>
              <Input
                id="lt-code"
                value={form.code}
                placeholder="e.g. maternity"
                onChange={(e) => set({ code: e.target.value.toLowerCase() })}
              />
              <p className="text-xs text-muted-foreground">
                Fixed once created; used in reports.
              </p>
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="lt-name">Name</Label>
            <Input
              id="lt-name"
              maxLength={MAX_LEAVE_TYPE_NAME_LENGTH}
              value={form.name}
              onChange={(e) => set({ name: e.target.value })}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="lt-quota">Allowance a year (days)</Label>
            <Input
              id="lt-quota"
              type="number"
              min={0}
              max={365}
              step={0.5}
              value={form.annual_quota}
              onChange={(e) => set({ annual_quota: e.target.value })}
            />
          </div>
          <div className="flex items-center gap-2">
            <Switch
              id="lt-paid"
              checked={form.is_paid}
              onCheckedChange={(v) => set({ is_paid: v })}
            />
            <Label htmlFor="lt-paid">Paid leave</Label>
          </div>
          <div className="flex items-center gap-2">
            <Switch
              id="lt-reason"
              checked={form.requires_reason}
              onCheckedChange={(v) => set({ requires_reason: v })}
            />
            <Label htmlFor="lt-reason">A reason is required</Label>
          </div>
          {!creating && (
            <div className="space-y-1.5">
              <Label htmlFor="lt-status">Status</Label>
              <Select
                value={form.status}
                onValueChange={(v) =>
                  set({ status: v as LeaveTypeForm["status"] })
                }
              >
                <SelectTrigger id="lt-status" aria-label="Status">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="active">Active</SelectItem>
                  <SelectItem value="archived">
                    Archived (no new requests)
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          )}
          {touched && problem && (
            <p role="alert" className="text-sm text-destructive">
              {problem}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending && (
                <Loader2 className="mr-1.5 h-4 w-4 animate-spin" />
              )}
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
