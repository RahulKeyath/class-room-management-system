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
    <footer className="flex items-center justify-center gap-5 px-4 pb-6 pt-2 text-xs text-muted-foreground">
      <button
        type="button"
        onClick={onOpenSupport}
        className="hover:text-foreground transition-colors cursor-pointer"
      >
        IT Support
      </button>
      <span aria-hidden="true" className="h-3 w-px bg-border" />
      <button
        type="button"
        onClick={onOpenPrivacy}
        className="hover:text-foreground transition-colors cursor-pointer"
      >
        Privacy
      </button>
    </footer>
  );
});
