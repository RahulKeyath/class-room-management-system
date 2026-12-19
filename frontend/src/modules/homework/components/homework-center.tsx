import { useEffect, useState } from "react";
import {
  BookOpenCheck,
  ClipboardList,
  Library,
  ListTodo,
  NotebookPen,
  Share2,
} from "lucide-react";

import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { AssignmentItem, ResourceItem } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { PERMISSIONS as P, hasCapability } from "@/lib/permissions";
import type { HomeworkTab } from "../lib";
import { AssignmentComposer } from "./assignment-composer";
import { AssignmentDetailSheet } from "./assignment-detail-sheet";
import {
  DEFAULT_BOARD_FILTERS,
  DEFAULT_MY_FILTERS,
  DEFAULT_RESOURCE_FILTERS,
  type BoardFilters,
  type MyFilters,
  type ResourceFilters,
} from "../filters";
import { AssignmentBoard, MyHomework } from "./assignment-lists";
import {
  HomeworkSummaryStrip,
  type SummaryFilter,
} from "./homework-summary-strip";
import { ResourceComposer } from "./resource-composer";
import { ResourceDialog, ResourcesLibrary } from "./resources-library";
import { SubmissionReviewSheet } from "./submission-review-sheet";

type Composer<T> = { editing: T | null } | null;

/** Which quick filter the page's filters are exactly, if any. */
function activeFilter(
  tab: HomeworkTab,
  my: MyFilters,
  board: BoardFilters,
  resources: ResourceFilters,
): SummaryFilter | undefined {
  if (tab === "my" && !my.search && my.state !== "all") return my.state;
  if (tab === "board" && !board.search && !board.mine) {
    if (board.needsGrading)
      return board.status === "all" && !board.week ? "grading" : undefined;
    if (board.status === "published") return board.week ? "week" : "active";
  }
  if (
    tab === "resources" &&
    resources.status === "published" &&
    resources.type === "all" &&
    !resources.pinned &&
    !resources.mine &&
    !resources.search
  )
    return "library";
  return undefined;
}

/**
 * The homework page (/homework): assignments, the work handed in for them,
 * and learning resources.
 *
 * - Learners (homework.submit) see what is set for them, hand work in,
 *   and read feedback; guardians (homework.self) follow a ward's homework
 *   and resources (a switcher with more than one) and change nothing.
 * - Accounts that browse (homework.view, .teach, .manage) get the
 *   assignments board and the resource library, with what is handed in on
 *   each; teachers set homework for the sections they teach, grade it and
 *   share resources; managers do so for anyone.
 *
 * What each part offers follows the account's permissions, never its
 * role; the API enforces the same.
 */
export function HomeworkCenter({
  wardId,
  onWardChange,
  tab: tabParam,
  onTabChange,
  openAssignmentId,
  openResourceId,
  onLinkHandled,
}: {
  /** A guardian's chosen ward (?ward_id=) */
  wardId?: number;
  onWardChange: (id: number | undefined) => void;
  /** The tab asked for (?tab=), if any */
  tab?: HomeworkTab;
  onTabChange: (tab: HomeworkTab) => void;
  /** An assignment to open on arrival (?assignment=) */
  openAssignmentId?: number;
  /** A resource to open on arrival (?resource=) */
  openResourceId?: number;
  /** The linked item was opened: its key may be cleared */
  onLinkHandled: () => void;
}) {
  const { permissions } = useAuth();
  const browse = hasCapability(permissions, "browseHomework");
  const teach = hasCapability(permissions, "teachHomework");
  const manage = hasCapability(permissions, "manageHomework");
  const submit = hasCapability(permissions, "submitHomework");
  // homework.view or .manage see every teacher's; teaching alone, one's own
  const seesAll = manage || permissions.has(P.HomeworkView);

  const tabs: HomeworkTab[] = browse
    ? submit
      ? ["board", "resources", "my"]
      : ["board", "resources"]
    : ["my", "resources"];
  const tab: HomeworkTab =
    tabParam && tabs.includes(tabParam) ? tabParam : tabs[0];

  const [myFilters, setMyFilters] = useState<MyFilters>(DEFAULT_MY_FILTERS);
  const [boardFilters, setBoardFilters] = useState<BoardFilters>(
    DEFAULT_BOARD_FILTERS,
  );
  const [resourceFilters, setResourceFilters] = useState<ResourceFilters>(
    DEFAULT_RESOURCE_FILTERS,
  );
  const [viewing, setViewing] = useState<number | null>(null);
  const [viewingResource, setViewingResource] = useState<number | null>(null);
  const [reviewing, setReviewing] = useState<AssignmentItem | null>(null);
  const [composer, setComposer] = useState<Composer<AssignmentItem>>(null);
  const [resourceComposer, setResourceComposer] =
    useState<Composer<ResourceItem>>(null);

  // A deep link opens its item (the API holds it to the account's reach:
  // the sheet says so if not), then is cleared from the URL, so the same
  // link opens it again later
  useEffect(() => {
    if (openAssignmentId === undefined) return;
    setViewing(openAssignmentId);
    onLinkHandled();
  }, [openAssignmentId, onLinkHandled]);
  useEffect(() => {
    if (openResourceId === undefined) return;
    setViewingResource(openResourceId);
    onLinkHandled();
  }, [openResourceId, onLinkHandled]);

  const quickFilter = (f: SummaryFilter) => {
    switch (f) {
      case "todo":
      case "overdue":
      case "handed_in":
        setMyFilters({ ...DEFAULT_MY_FILTERS, state: f });
        onTabChange("my");
        return;
      case "resources":
        setResourceFilters(DEFAULT_RESOURCE_FILTERS);
        onTabChange("resources");
        return;
      case "library":
        setResourceFilters({
          ...DEFAULT_RESOURCE_FILTERS,
          status: "published",
        });
        onTabChange("resources");
        return;
      case "active":
        setBoardFilters({ ...DEFAULT_BOARD_FILTERS, status: "published" });
        onTabChange("board");
        return;
      case "week":
        setBoardFilters({
          ...DEFAULT_BOARD_FILTERS,
          status: "published",
          week: true,
        });
        onTabChange("board");
        return;
      case "grading":
        setBoardFilters({ ...DEFAULT_BOARD_FILTERS, needsGrading: true });
        onTabChange("board");
        return;
    }
  };

  const edit = (item: AssignmentItem) => {
    setViewing(null);
    setComposer({ editing: item });
  };
  const review = (item: AssignmentItem) => {
    setViewing(null);
    setReviewing(item);
  };

  const my = (
    <MyHomework
      filters={myFilters}
      onFiltersChange={setMyFilters}
      wardId={wardId}
      onWardChange={onWardChange}
      onOpen={(item) => setViewing(item.id)}
    />
  );
  const resources = (
    <ResourcesLibrary
      mode={browse ? "library" : "my"}
      filters={resourceFilters}
      onFiltersChange={setResourceFilters}
      seesAll={seesAll}
      wardId={wardId}
      onWardChange={onWardChange}
      onEdit={
        teach ? (item) => setResourceComposer({ editing: item }) : undefined
      }
      onOpen={(item) => setViewingResource(item.id)}
    />
  );

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <header className="flex flex-col gap-4 rounded-2xl border bg-gradient-to-br from-primary/[0.06] via-background to-sky-500/[0.05] p-5 sm:flex-row sm:items-end sm:justify-between sm:p-6">
        <div className="flex min-w-0 items-start gap-3">
          <span className="hidden h-11 w-11 shrink-0 items-center justify-center rounded-xl border border-sky-500/20 bg-sky-500/10 text-sky-700 sm:flex dark:text-sky-300">
            <BookOpenCheck className="h-5 w-5" aria-hidden />
          </span>
          <div className="min-w-0">
            <h1 className="text-2xl font-bold tracking-tight text-foreground">
              {browse ? "Homework & Resources" : "My Homework"}
            </h1>
            <p className="mt-1 max-w-2xl text-sm text-muted-foreground">
              {manage
                ? "Every class's assignments, the work handed in for them, and the school's learning resources."
                : teach
                  ? "Set homework for the classes you teach, grade what is handed in, and share notes and links."
                  : browse
                    ? "Every class's assignments and the resource library."
                    : submit
                      ? "What is due, what you have handed in, your teachers' feedback, and class resources."
                      : "Your child's homework, what has been handed in, feedback, and class resources."}
            </p>
          </div>
        </div>
        {teach && (
          <div className="flex shrink-0 flex-wrap gap-2">
            <Button
              variant="outline"
              className="gap-1.5"
              onClick={() => setResourceComposer({ editing: null })}
            >
              <Share2 className="h-4 w-4" /> Share resource
            </Button>
            <Button
              className="gap-1.5"
              onClick={() => setComposer({ editing: null })}
            >
              <NotebookPen className="h-4 w-4" /> Set homework
            </Button>
          </div>
        )}
      </header>

      <HomeworkSummaryStrip
        scope={browse ? "board" : "self"}
        wardId={browse ? undefined : wardId}
        active={activeFilter(tab, myFilters, boardFilters, resourceFilters)}
        onFilter={quickFilter}
      />

      <Tabs
        value={tab}
        onValueChange={(v) => onTabChange(v as HomeworkTab)}
        className="space-y-4"
      >
        <TabsList className="flex h-auto w-full flex-wrap justify-start sm:w-auto">
          {tabs.map((t) =>
            t === "board" ? (
              <TabsTrigger key={t} value={t} className="gap-1.5">
                <ClipboardList className="h-4 w-4" /> Assignments Board
              </TabsTrigger>
            ) : t === "my" ? (
              <TabsTrigger key={t} value={t} className="gap-1.5">
                <ListTodo className="h-4 w-4" /> My Homework
              </TabsTrigger>
            ) : (
              <TabsTrigger key={t} value={t} className="gap-1.5">
                <Library className="h-4 w-4" /> Class Resources
              </TabsTrigger>
            ),
          )}
        </TabsList>
        {browse && (
          <TabsContent value="board">
            <AssignmentBoard
              filters={boardFilters}
              onFiltersChange={setBoardFilters}
              seesAll={seesAll}
              onOpen={(item) => setViewing(item.id)}
              onReview={review}
              onEdit={edit}
            />
          </TabsContent>
        )}
        {tabs.includes("my") && <TabsContent value="my">{my}</TabsContent>}
        <TabsContent value="resources">{resources}</TabsContent>
      </Tabs>

      <AssignmentDetailSheet
        assignmentId={viewing}
        wardId={browse ? undefined : wardId}
        onClose={() => setViewing(null)}
        onEdit={edit}
        onReview={review}
      />
      <SubmissionReviewSheet
        assignment={reviewing}
        onClose={() => setReviewing(null)}
      />
      <ResourceDialog
        resourceId={viewingResource}
        wardId={browse ? undefined : wardId}
        onClose={() => setViewingResource(null)}
      />
      {composer && (
        <AssignmentComposer
          key={composer.editing?.id ?? "new"}
          editing={composer.editing}
          onClose={() => setComposer(null)}
        />
      )}
      {resourceComposer && (
        <ResourceComposer
          key={resourceComposer.editing?.id ?? "new"}
          editing={resourceComposer.editing}
          onClose={() => setResourceComposer(null)}
        />
      )}
    </div>
  );
}
