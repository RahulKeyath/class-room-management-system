import {
  type Dispatch,
  type RefObject,
  type SetStateAction,
  useState,
} from "react";
import { AlertCircle, ArrowRight, Eye, EyeOff, Loader2 } from "lucide-react";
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
  "flex h-11 w-full rounded-xl border border-border/80 bg-background px-3.5 text-sm shadow-xs transition-colors placeholder:text-muted-foreground/70 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-glow/30 focus-visible:border-primary-glow disabled:cursor-not-allowed disabled:opacity-50";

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

      <div className="space-y-1.5">
        <div className="flex items-center justify-between gap-3">
          <label
            htmlFor="sign-in-email"
            className="text-xs font-medium text-foreground"
          >
            Email Address
          </label>
          {institution && (
            <span className="rounded-md border border-border/70 bg-muted/50 px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
              @{institution.domain}
            </span>
          )}
        </div>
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
          className={FIELD_CLASS}
        />
      </div>

      <div className="space-y-1.5">
        <div className="flex items-center justify-between gap-3">
          <label
            htmlFor="sign-in-password"
            className="text-xs font-medium text-foreground"
          >
            Password
          </label>
          <button
            type="button"
            onClick={onForgotPassword}
            className="text-xs font-medium text-primary-glow dark:text-sky-300 hover:underline underline-offset-4 cursor-pointer"
          >
            Forgot password?
          </button>
        </div>
        <div className="relative">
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
            className={cn(FIELD_CLASS, "pr-11")}
          />
          <button
            type="button"
            onClick={() => setShowPassword((v) => !v)}
            aria-label={showPassword ? "Hide password" : "Show password"}
            aria-pressed={showPassword}
            className="absolute right-1.5 top-1/2 flex h-8 w-8 -translate-y-1/2 items-center justify-center rounded-lg text-muted-foreground hover:bg-muted hover:text-foreground cursor-pointer"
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
          className="flex items-start gap-2 rounded-xl border border-destructive/25 bg-destructive/5 px-3.5 py-2.5 text-xs text-destructive"
        >
          <AlertCircle className="mt-px h-3.5 w-3.5 shrink-0" />
          <span>{credentialsError}</span>
        </div>
      )}

      <Button
        type="submit"
        disabled={isSubmitting}
        className="h-11 w-full rounded-xl text-sm font-semibold shadow-sm cursor-pointer"
      >
        {isSubmitting ? (
          <>
            <Loader2 className="animate-spin" />
            Signing in...
          </>
        ) : (
          <>
            {institution ? `Sign In to ${institution.shortName}` : "Sign In"}
            <ArrowRight />
          </>
        )}
      </Button>
    </form>
  );
}
