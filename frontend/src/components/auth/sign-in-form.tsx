import {
  type Dispatch,
  type RefObject,
  type SetStateAction,
  useState,
} from "react";
import {
  AlertCircle,
  ArrowRight,
  Eye,
  EyeOff,
  Loader2,
  Lock,
  Mail,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import type { Institution } from "@/lib/institutions";
import { cn } from "@/lib/utils";
import type { Credentials } from "./auth-constants";
import { InstitutionSearchSelect } from "./institution-search-select";

/** A problem with the form, shown next to the part it concerns. */
export interface SignInFormError {
  target: "institution" | "credentials";
  message: string;
}

const FIELD_CLASS =
  "flex h-12 w-full rounded-xl border border-slate-900/[0.11] bg-[#F8FAFD] pl-10 pr-3.5 text-sm text-foreground shadow-[inset_0_1px_2px_rgba(15,23,42,0.03)] transition-all duration-150 placeholder:text-muted-foreground/65 hover:border-slate-900/20 focus-visible:border-[#1E447A] focus-visible:bg-background focus-visible:outline-none focus-visible:ring-4 focus-visible:ring-[#1E447A]/10 disabled:cursor-not-allowed disabled:opacity-50 dark:border-white/[0.12] dark:bg-white/[0.03] dark:hover:border-white/20 dark:focus-visible:border-[#6B96D6] dark:focus-visible:bg-background/80 dark:focus-visible:ring-[#6B96D6]/15";

/**
 * The whole sign-in, in one form: the institution first (searched, never
 * listed), then the email and password of the account it issued.
 */
export function SignInForm({
  institution,
  isRestoringInstitution = false,
  onSelectInstitution,
  onClearInstitution,
  credentials,
  onCredentialsChange,
  error,
  isSubmitting,
  onSubmit,
  onForgotPassword,
  institutionInputRef,
  emailInputRef,
  passwordInputRef,
}: {
  institution?: Institution;
  isRestoringInstitution?: boolean;
  onSelectInstitution: (institution: Institution) => void;
  onClearInstitution: () => void;
  credentials: Credentials;
  onCredentialsChange: Dispatch<SetStateAction<Credentials>>;
  error?: SignInFormError;
  isSubmitting: boolean;
  onSubmit: () => void;
  onForgotPassword: () => void;
  institutionInputRef: RefObject<HTMLInputElement | null>;
  emailInputRef: RefObject<HTMLInputElement | null>;
  passwordInputRef: RefObject<HTMLInputElement | null>;
}) {
  const [showPassword, setShowPassword] = useState(false);
  const credentialsError =
    error?.target === "credentials" ? error.message : undefined;

  return (
    <form
      noValidate
      aria-label="Sign in"
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
      className="space-y-5"
    >
      <InstitutionSearchSelect
        value={institution}
        onSelect={onSelectInstitution}
        onClear={onClearInstitution}
        inputRef={institutionInputRef}
        isRestoring={isRestoringInstitution}
        error={error?.target === "institution" ? error.message : undefined}
        disabled={isSubmitting}
      />

      <div className="space-y-2">
        <div className="flex items-center justify-between gap-3">
          <label
            htmlFor="sign-in-email"
            className="text-[12px] font-semibold tracking-[0.01em] text-foreground/90"
          >
            Email Address
          </label>
          {institution && (
            <span className="login-font-mono rounded-md border border-[#1E447A]/15 bg-[#1E447A]/[0.05] px-1.5 py-0.5 text-[10px] font-medium text-[#1E447A] dark:border-[#6B96D6]/25 dark:bg-[#6B96D6]/10 dark:text-[#AFC8EE]">
              @{institution.domain}
            </span>
          )}
        </div>
        <div className="group/field relative">
          <Mail
            aria-hidden="true"
            className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground/80 transition-colors group-focus-within/field:text-[#1E447A] dark:group-focus-within/field:text-[#9BB8E8]"
          />
          <input
            ref={emailInputRef}
            id="sign-in-email"
            name="email"
            type="email"
            autoComplete="email"
            inputMode="email"
            spellCheck={false}
            disabled={isSubmitting}
            value={credentials.email}
            onChange={(e) =>
              onCredentialsChange((c) => ({ ...c, email: e.target.value }))
            }
            placeholder={
              institution ? `name@${institution.domain}` : "name@school.edu"
            }
            aria-invalid={credentialsError ? true : undefined}
            className={cn(
              FIELD_CLASS,
              credentialsError &&
                "border-destructive/60 focus-visible:border-destructive focus-visible:ring-destructive/15",
            )}
          />
        </div>
      </div>

      <div className="space-y-2">
        <div className="flex items-center justify-between gap-3">
          <label
            htmlFor="sign-in-password"
            className="text-[12px] font-semibold tracking-[0.01em] text-foreground/90"
          >
            Password
          </label>
          <button
            type="button"
            onClick={onForgotPassword}
            className="rounded-sm text-[12px] font-medium text-[#1E447A] transition-colors hover:text-[#122C54] hover:underline underline-offset-4 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1E447A]/30 dark:text-[#9BB8E8] dark:hover:text-[#C5D8F6] cursor-pointer"
          >
            Forgot password?
          </button>
        </div>
        <div className="group/field relative">
          <Lock
            aria-hidden="true"
            className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground/80 transition-colors group-focus-within/field:text-[#1E447A] dark:group-focus-within/field:text-[#9BB8E8]"
          />
          <input
            ref={passwordInputRef}
            id="sign-in-password"
            name="password"
            type={showPassword ? "text" : "password"}
            autoComplete="current-password"
            disabled={isSubmitting}
            value={credentials.password}
            onChange={(e) =>
              onCredentialsChange((c) => ({ ...c, password: e.target.value }))
            }
            placeholder="Enter your password"
            aria-invalid={credentialsError ? true : undefined}
            className={cn(
              FIELD_CLASS,
              "pr-12",
              credentialsError &&
                "border-destructive/60 focus-visible:border-destructive focus-visible:ring-destructive/15",
            )}
          />
          <button
            type="button"
            onClick={() => setShowPassword((v) => !v)}
            aria-label={showPassword ? "Hide password" : "Show password"}
            aria-pressed={showPassword}
            className="absolute right-2 top-1/2 flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded-lg text-muted-foreground transition-colors hover:bg-muted/80 hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1E447A]/30 cursor-pointer"
          >
            {showPassword ? (
              <EyeOff className="h-4 w-4" />
            ) : (
              <Eye className="h-4 w-4" />
            )}
          </button>
        </div>
      </div>

      {credentialsError && (
        <div
          role="alert"
          className="flex items-start gap-2.5 rounded-xl border border-destructive/25 bg-destructive/[0.06] px-3.5 py-2.5 text-xs font-medium text-destructive animate-in fade-in slide-in-from-top-1 duration-200"
        >
          <AlertCircle className="mt-px h-3.5 w-3.5 shrink-0" />
          <span>{credentialsError}</span>
        </div>
      )}

      <div className="pt-1">
        <Button
          type="submit"
          disabled={isSubmitting}
          className="group h-12 w-full rounded-xl bg-gradient-to-b from-[#1A2E52] to-[#0D1A33] text-sm font-semibold tracking-[0.01em] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.18),0_12px_28px_-10px_rgba(13,26,51,0.52)] transition-all duration-150 hover:from-[#213A66] hover:to-[#122244] hover:shadow-[inset_0_1px_0_rgba(255,255,255,0.22),0_16px_32px_-10px_rgba(13,26,51,0.6)] active:scale-[0.992] focus-visible:ring-4 focus-visible:ring-[#1E447A]/25 dark:from-[#F1F5FC] dark:to-[#DCE4F2] dark:text-[#0D1A33] dark:shadow-[inset_0_1px_0_rgba(255,255,255,0.8),0_12px_28px_-10px_rgba(0,0,0,0.45)] dark:hover:from-white dark:hover:to-[#E4EBF6] cursor-pointer"
        >
          {isSubmitting ? (
            <>
              <Loader2 className="animate-spin" />
              Signing in...
            </>
          ) : (
            <>
              <span className="truncate">
                {institution
                  ? `Sign In to ${institution.shortName}`
                  : "Sign In"}
              </span>
              <ArrowRight className="transition-transform duration-150 group-hover:translate-x-0.5" />
            </>
          )}
        </Button>
      </div>
    </form>
  );
}
