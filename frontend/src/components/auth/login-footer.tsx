import { memo } from "react";

/** Quiet links at the foot of the sign-in column. */
export const LoginFooter = memo(function LoginFooter({
  onOpenSupport,
  onOpenPrivacy,
}: {
  onOpenSupport: () => void;
  onOpenPrivacy: () => void;
}) {
  return (
    <footer className="relative z-10 flex items-center justify-center gap-6 px-4 pb-7 pt-2 text-[11px] font-medium tracking-[0.02em] text-muted-foreground/85">
      <button
        type="button"
        onClick={onOpenSupport}
        className="rounded-md px-1.5 py-1 transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#245294]/30 cursor-pointer"
      >
        IT Support
      </button>
      <span aria-hidden="true" className="h-1 w-1 rounded-full bg-border" />
      <button
        type="button"
        onClick={onOpenPrivacy}
        className="rounded-md px-1.5 py-1 transition-colors hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#245294]/30 cursor-pointer"
      >
        Privacy
      </button>
    </footer>
  );
});
