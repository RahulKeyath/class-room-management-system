import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";

/** The signed-in user's institution, fetched alone (and cached) by its id. */
export function useSchool() {
  const { user } = useAuth();
  const institutionId = user.institution_id;
  const { data } = useQuery({
    queryKey: ["institution", institutionId],
    queryFn: () => api.getInstitution(institutionId!),
    enabled: Boolean(institutionId),
    staleTime: Infinity,
  });
  return data;
}
