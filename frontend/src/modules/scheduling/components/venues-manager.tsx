import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AlertCircle, Loader2, MapPin, Pencil, Plus } from "lucide-react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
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
import { Textarea } from "@/components/ui/textarea";
import {
  VENUE_TYPES,
  api,
  apiErrorMessage,
  type Venue,
  type VenueInput,
  type VenueType,
} from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { cn } from "@/lib/utils";
import { SCHEDULES_KEY, VENUE_TYPE_LABELS, scheduleKeys } from "../lib";

/**
 * The institution's classrooms, halls, labs and areas (scheduling.manage):
 * added, edited, and taken out of use. An inactive venue keeps its bookings'
 * history but is offered for no new booking; one with bookings to come
 * cannot be taken out of use until they are moved or cancelled.
 */
export function VenuesManager() {
  const { user } = useAuth();
  const client = useQueryClient();
  const [editing, setEditing] = useState<Venue | "new" | null>(null);
  const venues = useQuery({
    queryKey: scheduleKeys.venues(user.institution_id, "events", "all"),
    queryFn: () => api.getVenues({ status: "all" }),
  });
  const toggle = useMutation({
    mutationFn: (v: Venue) =>
      api.setVenueStatus(v.id, v.status === "active" ? "inactive" : "active"),
    onSuccess: (v) => {
      toast.success(
        v.status === "active"
          ? `${v.name} is back in use`
          : `${v.name} is out of use`,
      );
      void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
    },
    onError: (err) =>
      toast.error("Could not change it", {
        description: apiErrorMessage(err),
      }),
  });
  const list = venues.data?.venues ?? [];

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {list.length > 0
            ? `${list.filter((v) => v.status === "active").length} in use, ${list.filter((v) => v.status !== "active").length} out of use`
            : "Rooms and areas that can be booked."}
        </p>
        <Button className="gap-1.5" onClick={() => setEditing("new")}>
          <Plus className="h-4 w-4" /> Add venue
        </Button>
      </div>

      {venues.isError ? (
        <Alert variant="destructive">
          <AlertCircle className="h-4 w-4" />
          <AlertTitle>Venues could not be loaded</AlertTitle>
          <AlertDescription>{apiErrorMessage(venues.error)}</AlertDescription>
        </Alert>
      ) : venues.isPending ? (
        <Skeleton className="h-48 w-full rounded-2xl" />
      ) : list.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed py-14 text-center">
          <MapPin className="mb-3 h-9 w-9 text-muted-foreground/60" />
          <p className="font-medium">No venues yet</p>
          <p className="mt-1 max-w-sm text-sm text-muted-foreground">
            Add classrooms, exam halls, labs and campus areas so tests and
            events can be booked into them.
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto rounded-2xl border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Venue</TableHead>
                <TableHead>Type</TableHead>
                <TableHead className="hidden md:table-cell">Where</TableHead>
                <TableHead className="text-right">Seats</TableHead>
                <TableHead>In use</TableHead>
                <TableHead className="w-12" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((v) => (
                <TableRow
                  key={v.id}
                  data-testid="venue-row"
                  className={cn(
                    v.status !== "active" && "text-muted-foreground",
                  )}
                >
                  <TableCell>
                    <span className="font-medium">{v.name}</span>
                    <span className="block font-mono text-[11px] text-muted-foreground">
                      {v.code}
                    </span>
                  </TableCell>
                  <TableCell>
                    <Badge variant="outline" className="font-normal">
                      {VENUE_TYPE_LABELS[v.venue_type]}
                    </Badge>
                  </TableCell>
                  <TableCell className="hidden md:table-cell">
                    {[v.building, v.floor && `Floor ${v.floor}`]
                      .filter(Boolean)
                      .join(" · ") || "—"}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {v.capacity}
                  </TableCell>
                  <TableCell>
                    <Switch
                      checked={v.status === "active"}
                      disabled={
                        toggle.isPending && toggle.variables?.id === v.id
                      }
                      onCheckedChange={() => toggle.mutate(v)}
                      aria-label={`${v.name} in use`}
                    />
                  </TableCell>
                  <TableCell>
                    <Button
                      variant="ghost"
                      size="icon"
                      onClick={() => setEditing(v)}
                      aria-label={`Edit ${v.name}`}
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
        <VenueDialog
          key={editing === "new" ? "new" : editing.id}
          venue={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

function VenueDialog({
  venue,
  onClose,
}: {
  venue: Venue | null;
  onClose: () => void;
}) {
  const client = useQueryClient();
  const [name, setName] = useState(venue?.name ?? "");
  const [code, setCode] = useState(venue?.code ?? "");
  const [venueType, setVenueType] = useState<VenueType>(
    venue?.venue_type ?? "classroom",
  );
  const [building, setBuilding] = useState(venue?.building ?? "");
  const [floor, setFloor] = useState(venue?.floor ?? "");
  const [capacity, setCapacity] = useState(String(venue?.capacity ?? 40));
  const [notes, setNotes] = useState(venue?.notes ?? "");
  const [error, setError] = useState<string | null>(null);

  const save = useMutation({
    mutationFn: (input: VenueInput) =>
      venue ? api.updateVenue(venue.id, input) : api.createVenue(input),
    onSuccess: (v) => {
      toast.success(venue ? "Venue updated" : `${v.name} added`);
      void client.invalidateQueries({ queryKey: SCHEDULES_KEY });
      onClose();
    },
    onError: (err) => setError(apiErrorMessage(err)),
  });

  const submit = () => {
    setError(null);
    const seats = Number(capacity);
    if (!name.trim()) return setError("Give the venue a name.");
    if (!Number.isInteger(seats) || seats < 1 || seats > 50000)
      return setError("Seats must be a whole number from 1 to 50,000.");
    save.mutate({
      name: name.trim(),
      code: code.trim(),
      venue_type: venueType,
      building: building.trim(),
      floor: floor.trim(),
      capacity: seats,
      notes: notes.trim(),
    });
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !save.isPending && onClose()}>
      <DialogContent className="w-[calc(100vw-2rem)] max-w-lg">
        <DialogHeader>
          <DialogTitle>{venue ? "Edit venue" : "Add a venue"}</DialogTitle>
          <DialogDescription>
            The code is how the timetable refers to it (its room number).
          </DialogDescription>
        </DialogHeader>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="venue-name">Name</Label>
            <Input
              id="venue-name"
              value={name}
              maxLength={100}
              onChange={(e) => setName(e.target.value)}
              placeholder="e.g. Main Exam Hall"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="venue-code">Code</Label>
            <Input
              id="venue-code"
              value={code}
              maxLength={50}
              onChange={(e) => setCode(e.target.value)}
              placeholder="From the name"
              className="font-mono uppercase"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Type</Label>
            <Select
              value={venueType}
              onValueChange={(v) => setVenueType(v as VenueType)}
            >
              <SelectTrigger aria-label="Venue type">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {VENUE_TYPES.map((t) => (
                  <SelectItem key={t} value={t}>
                    {VENUE_TYPE_LABELS[t]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="venue-building">Building</Label>
            <Input
              id="venue-building"
              value={building}
              maxLength={80}
              onChange={(e) => setBuilding(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="venue-floor">Floor</Label>
            <Input
              id="venue-floor"
              value={floor}
              maxLength={40}
              onChange={(e) => setFloor(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="venue-capacity">Seats</Label>
            <Input
              id="venue-capacity"
              type="number"
              inputMode="numeric"
              min={1}
              max={50000}
              value={capacity}
              onChange={(e) => setCapacity(e.target.value)}
            />
          </div>
          <div className="space-y-1.5 sm:col-span-2">
            <Label htmlFor="venue-notes">Notes</Label>
            <Textarea
              id="venue-notes"
              rows={2}
              maxLength={500}
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              placeholder="Projector, accessible entrance…"
            />
          </div>
        </div>
        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}
        <DialogFooter className="gap-2 sm:gap-2">
          <Button variant="ghost" onClick={onClose} disabled={save.isPending}>
            Cancel
          </Button>
          <Button onClick={submit} disabled={save.isPending}>
            {save.isPending && (
              <Loader2 className="mr-2 h-4 w-4 animate-spin" />
            )}
            {venue ? "Save changes" : "Add venue"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
