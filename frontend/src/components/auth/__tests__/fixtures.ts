import type { Institution } from "@/lib/institutions";

function institution(
  fields: Pick<
    Institution,
    "id" | "name" | "shortName" | "code" | "city" | "domain"
  >,
): Institution {
  return {
    type: "K-12 Campus",
    campus: "Main Campus",
    established: 1998,
    motto: "",
    gradient: "from-blue-500 to-indigo-600",
    ...fields,
  };
}

export const NORTHGATE = institution({
  id: 1,
  name: "Northgate Academy",
  shortName: "Northgate",
  code: "NGA-01",
  city: "Boston",
  domain: "northgate.edu",
});

export const BEACON = institution({
  id: 2,
  name: "Beacon International School",
  shortName: "Beacon",
  code: "BIS-02",
  city: "Pune",
  domain: "beacon.edu",
});

export const NORTHFIELD = institution({
  id: 3,
  name: "Northfield College",
  shortName: "Northfield",
  code: "NFC-03",
  city: "Leeds",
  domain: "northfield.ac.uk",
});

export const DIRECTORY = [NORTHGATE, BEACON, NORTHFIELD];

/** The server's search: a case-insensitive match on name, short name, code, city or domain, by name. */
export async function searchDirectory(q: string): Promise<Institution[]> {
  const term = q.trim().toLowerCase();
  return DIRECTORY.filter((i) =>
    [i.name, i.shortName, i.code, i.city, i.domain].some((f) =>
      f.toLowerCase().includes(term),
    ),
  ).sort((a, b) => a.name.localeCompare(b.name));
}

export const sleep = (ms: number) =>
  new Promise<void>((resolve) => setTimeout(resolve, ms));
