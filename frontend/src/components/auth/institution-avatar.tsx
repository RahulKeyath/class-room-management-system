import { cn } from "@/lib/utils";
import { type Institution, getInstitutionInitials } from "@/lib/institutions";

const SIZES = {
  xs: "h-7 w-7 text-[10px] rounded-lg",
  sm: "h-9 w-9 text-xs rounded-xl",
  md: "h-11 w-11 text-sm rounded-xl",
  lg: "h-12 w-12 text-base rounded-2xl",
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
        "shrink-0 flex items-center justify-center bg-gradient-to-br text-white font-semibold tracking-wider shadow-[inset_0_1px_0_rgba(255,255,255,0.28),0_4px_12px_-4px_rgba(15,23,42,0.35)] ring-1 ring-inset ring-white/20",
        institution.gradient,
        className,
      )}
    >
      {getInstitutionInitials(institution)}
    </div>
  );
}
