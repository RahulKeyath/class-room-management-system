import { keepPreviousData, useQuery } from "@tanstack/react-query";

import { api, type HomeworkAudience, type HomeworkOptions } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import { homeworkKeys } from "./lib";

/**
 * What the account may set homework for and share with (the API's options):
 * the institution's grades and sections with homework.manage, the sections
 * it teaches otherwise, and students found by name. Loaded once a form opens.
 */
export function useHomeworkOptions(q = "") {
  const { user } = useAuth();
  return useQuery({
    queryKey: homeworkKeys.options(user.institution_id, q),
    queryFn: () => api.getHomeworkOptions(q),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  });
}

/** The audiences the options allow: homework is never school-wide. */
export function audiencesFor(
  options: HomeworkOptions | undefined,
  allowSchool: boolean,
): HomeworkAudience[] {
  const out: HomeworkAudience[] = [];
  if (allowSchool && options?.can_share_school) out.push("school");
  if (options?.can_target_grades) out.push("grades");
  out.push("sections", "individuals");
  return out;
}
