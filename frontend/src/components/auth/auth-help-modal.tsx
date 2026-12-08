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
      <DialogHeader>
        <div className="mb-1 flex h-9 w-9 items-center justify-center rounded-lg bg-primary-glow/10 text-primary-glow">
          <LifeBuoy className="h-4 w-4" />
        </div>
        <DialogTitle>Sign-in help</DialogTitle>
        <DialogDescription>
          {institution
            ? `Accounts at ${institution.name} are issued and reset by its administrators.`
            : "Accounts are issued and reset by your institution's administrators."}
        </DialogDescription>
      </DialogHeader>

      <div className="space-y-3 text-xs">
        <section className="rounded-xl border border-border/80 p-3.5">
          <p className="flex items-center gap-1.5 font-semibold text-foreground">
            <KeyRound className="h-3.5 w-3.5 text-muted-foreground" />
            Forgotten your password?
          </p>
          <p className="mt-1 leading-relaxed text-muted-foreground">
            Passwords are reset by your institution, not here. Ask your
            administrator or IT office to set a new one, then sign in with the
            same email.
          </p>
        </section>

        <section className="rounded-xl border border-border/80 p-3.5">
          <p className="font-semibold text-foreground">IT helpdesk</p>
          {institution ? (
            <p className="mt-1 text-muted-foreground">
              {institution.shortName}:{" "}
              <span className="font-mono text-foreground">
                helpdesk@{institution.domain}
              </span>
            </p>
          ) : (
            <p className="mt-1 leading-relaxed text-muted-foreground">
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
      <DialogHeader>
        <div className="mb-1 flex h-9 w-9 items-center justify-center rounded-lg bg-primary-glow/10 text-primary-glow">
          <ShieldCheck className="h-4 w-4" />
        </div>
        <DialogTitle>Privacy</DialogTitle>
        <DialogDescription>
          How {PLATFORM_NAME} handles your sign-in.
        </DialogDescription>
      </DialogHeader>
      <ul className="list-disc space-y-2 pl-4 text-xs leading-relaxed text-muted-foreground">
        <li>
          Your email and password are checked only against the account{" "}
          {institution ? institution.name : "the institution you select"} issued
          you. Accounts at other institutions are never consulted.
        </li>
        <li>Passwords are stored only as salted Argon2id hashes.</li>
        <li>
          Repeated failed attempts on an account are slowed down to protect it.
        </li>
        <li>
          Your session ends when you sign out or close this browser tab. On this
          device, the sign-in screen remembers only the institution you last
          chose.
        </li>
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
      <DialogContent className="sm:max-w-md">
        {topic === "privacy" ? (
          <PrivacyNote institution={institution} />
        ) : (
          <AccessHelp
            institution={institution}
            onUseDemoAccount={onUseDemoAccount}
          />
        )}
        <div className="flex justify-end">
          <Button size="sm" onClick={onClose} className="cursor-pointer">
            Done
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
});
