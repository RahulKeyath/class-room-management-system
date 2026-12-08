import { cn } from "@/lib/utils";
import { type Institution, getInstitutionInitials } from "@/lib/institutions";

const SIZES = {
  xs: "h-7 w-7 text-[10px] rounded-md",
  sm: "h-9 w-9 text-xs rounded-lg",
  md: "h-11 w-11 text-sm rounded-xl",
  lg: "h-12 w-12 text-base rounded-xl",
} as const;

/** An institution's initials on its gradient: its crest, wherever it is named. */
export function InstitutionAvatar({
  institution,
  size = "md",
  className,
}: {
  institution: Institution;
  size?: keyof typeof SIZES;
  className?: string;
}) {
  return (
    <div
      aria-hidden="true"
      className={cn(
        SIZES[size],
        "shrink-0 flex items-center justify-center bg-gradient-to-br text-white font-semibold tracking-wide shadow-sm ring-1 ring-inset ring-white/15",
        institution.gradient,
        className,
      )}
    >
      {getInstitutionInitials(institution)}
    </div>
  );
}
