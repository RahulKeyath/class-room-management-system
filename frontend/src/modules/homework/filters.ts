import type { AssignmentStatus, ResourceStatus, ResourceType } from "@/lib/api";

/** A filter's "no filter" value. */
export const ALL = "all";

/** What a learner's list may be narrowed to. */
export const MY_STATES = [
  { value: ALL, label: "All" },
  { value: "todo", label: "To do" },
  { value: "overdue", label: "Overdue" },
  { value: "handed_in", label: "Handed in" },
] as const;
export type MyState = (typeof MY_STATES)[number]["value"];

/** Each of a learner's filters as the API's states (comma-separated). */
export const STATE_QUERY: Record<MyState, string | undefined> = {
  all: undefined,
  todo: "pending,returned",
  overdue: "overdue",
  handed_in: "submitted,graded",
};

export interface MyFilters {
  state: MyState;
  search: string;
}
export const DEFAULT_MY_FILTERS: MyFilters = { state: ALL, search: "" };

export interface BoardFilters {
  status: AssignmentStatus | typeof ALL;
  mine: boolean;
  needsGrading: boolean;
  week: boolean;
  search: string;
}
export const DEFAULT_BOARD_FILTERS: BoardFilters = {
  status: ALL,
  mine: false,
  needsGrading: false,
  week: false,
  search: "",
};

export interface ResourceFilters {
  type: ResourceType | typeof ALL;
  status: ResourceStatus | typeof ALL;
  pinned: boolean;
  mine: boolean;
  search: string;
}
export const DEFAULT_RESOURCE_FILTERS: ResourceFilters = {
  type: ALL,
  status: ALL,
  pinned: false,
  mine: false,
  search: "",
};
