import { useQuery } from "@tanstack/react-query";

import { api } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";

/** The signed-in user's institution, from the public list the sign-in page loads (cached). */
export function useSchool() {
  const { user } = useAuth();
  const institutions = useQuery({
    queryKey: ["institutions"],
    queryFn: api.getInstitutions,
    staleTime: Infinity,
  });
  return institutions.data?.find((i) => i.id === user.institution_id);
}
