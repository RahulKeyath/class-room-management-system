import { memo } from "react";
import { KeyRound, LifeBuoy, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import type { Institution } from "@/lib/institutions";
import {
  type Credentials,
  type HelpTopic,
  DEMO_LOGIN_ENABLED,
  DEMO_ROLES,
  PLATFORM_NAME,
  getDemoCredentials,
} from "./auth-constants";

/** The demo accounts on the selected institution's domain, each one click from the form. */
function DemoAccounts({
  institution,
  onUse,
}: {
  institution?: Institution;
  onUse: (credentials: Credentials) => void;
}) {
  return (
    <section className="rounded-xl border border-dashed border-border bg-muted/40 p-3.5">
      <p className="text-xs font-semibold text-foreground">Demo accounts</p>
      {institution ? (
        <>
          <p className="mt-0.5 text-[11px] text-muted-foreground">
            Seeded on the demo institutions only.
          </p>
          <ul className="mt-2.5 space-y-1">
            {DEMO_ROLES.map(({ role, label }) => {
              const creds = getDemoCredentials(role, institution);
              if (!creds.email) return null;
              return (
                <li
                  key={role}
                  className="flex items-center justify-between gap-3 text-[11px]"
                >
                  <span className="min-w-0 truncate font-mono text-muted-foreground">
                    <span className="font-sans font-medium text-foreground">
                      {label}
                    </span>{" "}
                    {creds.email} / {creds.password}
                  </span>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    className="h-6 shrink-0 px-2 text-[11px] cursor-pointer"
                    onClick={() => onUse(creds)}
                  >
                    Use
                  </Button>
                </li>
              );
            })}
          </ul>
        </>
      ) : (
        <p className="mt-0.5 text-[11px] text-muted-foreground">
          Select a demo institution first; its demo accounts are listed here.
        </p>
      )}
    </section>
  );
}

function AccessHelp({
  institution,
  onUseDemoAccount,
}: {
  institution?: Institution;
  onUseDemoAccount: (credentials: Credentials) => void;
}) {
  return (
    <>
      <DialogHeader className="space-y-2">
        <div className="mb-1 flex h-10 w-10 items-center justify-center rounded-xl border border-[#245294]/15 bg-[#162749]/[0.06] text-[#1D3E73] dark:border-white/10 dark:bg-white/[0.06] dark:text-[#C8D8F2]">
          <LifeBuoy className="h-[18px] w-[18px]" />
        </div>
        <DialogTitle className="login-font-serif text-[1.65rem] font-normal tracking-tight">
          Sign-in help
        </DialogTitle>
        <DialogDescription className="text-[13px] leading-relaxed">
          {institution
            ? `Accounts at ${institution.name} are issued and reset by its administrators.`
            : "Accounts are issued and reset by your institution's administrators."}
        </DialogDescription>
      </DialogHeader>

      <div className="space-y-3 pt-1 text-xs">
        <section className="rounded-2xl border border-border/75 bg-muted/25 p-4">
          <p className="flex items-center gap-2 font-semibold text-foreground">
            <KeyRound className="h-3.5 w-3.5 text-[#245294] dark:text-[#9BB8E8]" />
            Forgotten your password?
          </p>
          <p className="mt-1.5 leading-relaxed text-muted-foreground">
            Passwords are reset by your institution, not here. Ask your
            administrator or IT office to set a new one, then sign in with the
            same email.
          </p>
        </section>

        <section className="rounded-2xl border border-border/75 bg-muted/25 p-4">
          <p className="font-semibold text-foreground">IT helpdesk</p>
          {institution ? (
            <p className="mt-1.5 text-muted-foreground">
              {institution.shortName}:{" "}
              <span className="login-font-mono rounded-md border border-border/70 bg-background px-1.5 py-0.5 text-[11px] text-foreground">
                helpdesk@{institution.domain}
              </span>
            </p>
          ) : (
            <p className="mt-1.5 leading-relaxed text-muted-foreground">
              Contact your school's IT office. Select your institution to see
              its helpdesk address.
            </p>
          )}
        </section>

        {DEMO_LOGIN_ENABLED && (
          <DemoAccounts institution={institution} onUse={onUseDemoAccount} />
        )}
      </div>
    </>
  );
}

function PrivacyNote({ institution }: { institution?: Institution }) {
  return (
    <>
      <DialogHeader className="space-y-2">
        <div className="mb-1 flex h-10 w-10 items-center justify-center rounded-xl border border-[#245294]/15 bg-[#162749]/[0.06] text-[#1D3E73] dark:border-white/10 dark:bg-white/[0.06] dark:text-[#C8D8F2]">
          <ShieldCheck className="h-[18px] w-[18px]" />
        </div>
        <DialogTitle className="login-font-serif text-[1.65rem] font-normal tracking-tight">
          Privacy
        </DialogTitle>
        <DialogDescription className="text-[13px] leading-relaxed">
          How {PLATFORM_NAME} handles your sign-in.
        </DialogDescription>
      </DialogHeader>
      <ul className="space-y-2.5 pt-1 text-xs leading-relaxed text-muted-foreground">
        {[
          `Your email and password are checked only against the account ${
            institution ? institution.name : "the institution you select"
          } issued you. Accounts at other institutions are never consulted.`,
          "Passwords are stored only as salted Argon2id hashes.",
          "Repeated failed attempts on an account are slowed down to protect it.",
          "Your session ends when you sign out or close this browser tab. On this device, the sign-in screen remembers only the institution you last chose.",
        ].map((line) => (
          <li
            key={line}
            className="flex items-start gap-2.5 rounded-xl border border-border/60 bg-muted/20 px-3.5 py-2.5"
          >
            <span
              aria-hidden="true"
              className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-[#245294]/70 dark:bg-[#9BB8E8]/80"
            />
            <span>{line}</span>
          </li>
        ))}
      </ul>
    </>
  );
}

export const AuthHelpModal = memo(function AuthHelpModal({
  topic,
  onClose,
  institution,
  onUseDemoAccount,
}: {
  topic: HelpTopic | null;
  onClose: () => void;
  institution?: Institution;
  onUseDemoAccount: (credentials: Credentials) => void;
}) {
  return (
    <Dialog open={topic !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="login-font-sans sm:max-w-md sm:rounded-[24px] border-border/80 bg-card/98 p-6 shadow-[0_30px_80px_-20px_rgba(15,23,42,0.28)] backdrop-blur-xl">
        {topic === "privacy" ? (
          <PrivacyNote institution={institution} />
        ) : (
          <AccessHelp
            institution={institution}
            onUseDemoAccount={onUseDemoAccount}
          />
        )}
        <div className="flex justify-end pt-1">
          <Button
            size="sm"
            onClick={onClose}
            className="h-9 rounded-xl bg-gradient-to-b from-[#162749] to-[#0E1B36] px-5 text-xs font-semibold text-white shadow-sm hover:from-[#1C325E] hover:to-[#132447] dark:from-[#EDF2FA] dark:to-[#D6DFEE] dark:text-[#0E1B36] cursor-pointer"
          >
            Done
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
});
