import { useCallback, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, apiErrorStatus } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import {
  type Institution,
  clearLastInstitution,
  loadLastInstitutionId,
  saveLastInstitution,
} from "@/lib/institutions";
import {
  type Credentials,
  type HelpTopic,
  type LoginView,
  type SignInFormError,
  AuthHelpModal,
  EMPTY_CREDENTIALS,
  LoginFooter,
  LoginShowcase,
  MobileBrand,
  RegisterInstitutionStep,
  SignInForm,
} from "@/components/auth";

/** The remembered institution, alone; forgotten once the directory no longer has it. */
async function fetchRememberedInstitution(id: number): Promise<Institution> {
  try {
    return await api.getInstitution(id);
  } catch (err) {
    const status = apiErrorStatus(err);
    if (status === 404 || status === 400) clearLastInstitution();
    throw err;
  }
}

export function LoginPage() {
  const { login } = useAuth();

  const [view, setView] = useState<LoginView>("sign-in");
  // undefined: nothing chosen yet, so the remembered institution (if any)
  // stands; null: the user cleared the choice
  const [choice, setChoice] = useState<Institution | null>();
  const [credentials, setCredentials] =
    useState<Credentials>(EMPTY_CREDENTIALS);
  const [formError, setFormError] = useState<SignInFormError>();
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [helpTopic, setHelpTopic] = useState<HelpTopic | null>(null);

  const institutionInputRef = useRef<HTMLInputElement>(null);
  const emailInputRef = useRef<HTMLInputElement>(null);
  const passwordInputRef = useRef<HTMLInputElement>(null);

  // localStorage is only available client-side, so the remembered institution
  // is read after mount, then fetched alone: never the directory
  const [rememberedId, setRememberedId] = useState<number>();
  useEffect(() => setRememberedId(loadLastInstitutionId()), []);
  const remembered = useQuery({
    queryKey: ["institution", rememberedId],
    queryFn: () => fetchRememberedInstitution(rememberedId!),
    enabled: rememberedId !== undefined && choice === undefined,
    retry: false,
    staleTime: Infinity,
  });

  const institution =
    choice === undefined ? remembered.data : (choice ?? undefined);
  const isRestoring =
    choice === undefined && rememberedId !== undefined && remembered.isPending;

  const selectInstitution = useCallback((inst: Institution, email?: string) => {
    setChoice(inst);
    saveLastInstitution(inst);
    setFormError(undefined);
    if (email !== undefined) setCredentials((c) => ({ ...c, email }));
    // On to the next empty field
    const next =
      (email ?? emailInputRef.current?.value)
        ? passwordInputRef
        : emailInputRef;
    next.current?.focus();
  }, []);

  // A password typed for one institution is never sent to another
  const clearInstitution = useCallback(() => {
    setChoice(null);
    setCredentials((c) => ({ ...c, password: "" }));
    setFormError(undefined);
  }, []);

  const handleSubmit = useCallback(async () => {
    if (isSubmitting) return;
    if (!institution) {
      setFormError({
        target: "institution",
        message: "Please search and select your institution first.",
      });
      institutionInputRef.current?.focus();
      return;
    }
    const email = credentials.email.trim();
    if (!email || !credentials.password) {
      setFormError({
        target: "credentials",
        message: "Enter your email address and password.",
      });
      (email ? passwordInputRef : emailInputRef).current?.focus();
      return;
    }

    setFormError(undefined);
    setIsSubmitting(true);
    const result = await login({
      institutionId: institution.id,
      email,
      password: credentials.password,
    });
    if (result.ok) {
      setIsSubmitting(false);
      toast.success("Welcome back!", {
        description: `Signed in to ${institution.name}.`,
      });
      return;
    }
    // Re-enabled before it can take the focus back
    flushSync(() => {
      setIsSubmitting(false);
      setFormError({ target: "credentials", message: result.error });
    });
    passwordInputRef.current?.focus();
  }, [credentials, institution, isSubmitting, login]);

  const fillDemoAccount = useCallback((creds: Credentials) => {
    setCredentials(creds);
    setFormError(undefined);
    setHelpTopic(null);
  }, []);

  const closeHelp = useCallback(() => setHelpTopic(null), []);
  const openSupport = useCallback(() => setHelpTopic("access"), []);
  const openPrivacy = useCallback(() => setHelpTopic("privacy"), []);

  return (
    <div className="login-font-sans relative flex min-h-screen w-full bg-[#F5F7FB] text-foreground antialiased selection:bg-[#1E447A]/15 selection:text-[#0D1A33] dark:bg-[#090F1D]">
      {/* Registering is not signing in to anyone yet */}
      <LoginShowcase
        institution={view === "register" ? undefined : institution}
      />

      <main className="relative flex min-h-screen min-w-0 flex-1 flex-col overflow-x-clip">
        {/* Whisper-quiet atmospheric surface depth */}
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-0 overflow-hidden"
        >
          <div className="absolute -right-28 -top-28 h-[28rem] w-[28rem] rounded-full bg-[#245294]/[0.06] blur-3xl dark:bg-[#3A6BB8]/[0.12]" />
          <div className="absolute -bottom-32 left-1/4 h-[24rem] w-[24rem] rounded-full bg-[#C9AD74]/[0.07] blur-3xl dark:bg-[#C9AD74]/[0.06]" />
          <div className="login-surface-grid absolute inset-0" />
        </div>

        <div className="relative z-10 flex flex-1 items-center justify-center px-5 py-9 sm:px-8 lg:px-14 xl:px-20">
          {view === "register" ? (
            <div className="w-full max-w-2xl">
              <RegisterInstitutionStep
                onCancel={() => setView("sign-in")}
                onSuccess={(inst, adminEmail) => {
                  setView("sign-in");
                  selectInstitution(inst, adminEmail);
                }}
              />
            </div>
          ) : (
            <div className="w-full max-w-[440px] animate-in fade-in slide-in-from-bottom-2 duration-500">
              <MobileBrand institution={institution} />

              <header className="mb-7">
                <p className="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.2em] text-[#1E447A] dark:text-[#9BB8E8]">
                  <span
                    aria-hidden="true"
                    className="h-px w-5 bg-[#B89B63]/80 dark:bg-[#C9AD74]/75"
                  />
                  {institution ? institution.shortName : "Campus access"}
                </p>
                <h1 className="login-font-serif mt-2.5 text-[2.65rem] font-normal leading-[1.05] tracking-[-0.028em] text-[#0E1A32] dark:text-white">
                  Sign in
                </h1>
                <p className="mt-2 text-[14px] leading-relaxed text-muted-foreground">
                  Choose your institution, then use the account it issued you.
                </p>
              </header>

              <div className="relative rounded-[24px] border border-slate-900/[0.08] bg-card/95 p-6 shadow-[0_24px_64px_-24px_rgba(14,26,50,0.16),0_4px_16px_-4px_rgba(14,26,50,0.05)] backdrop-blur-xl sm:p-8 dark:border-white/[0.09] dark:bg-[#0F172A]/85 dark:shadow-[0_28px_70px_-24px_rgba(0,0,0,0.65)]">
                {/* Subtle top specular hairline */}
                <div
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-x-8 top-0 h-px bg-gradient-to-r from-transparent via-white to-transparent dark:via-white/20"
                />
                <SignInForm
                  institution={institution}
                  isRestoringInstitution={isRestoring}
                  onSelectInstitution={selectInstitution}
                  onClearInstitution={clearInstitution}
                  credentials={credentials}
                  onCredentialsChange={setCredentials}
                  error={formError}
                  isSubmitting={isSubmitting}
                  onSubmit={() => void handleSubmit()}
                  onForgotPassword={openSupport}
                  institutionInputRef={institutionInputRef}
                  emailInputRef={emailInputRef}
                  passwordInputRef={passwordInputRef}
                />
              </div>

              <div className="mt-7 flex items-center justify-center gap-1.5 text-[12.5px] text-muted-foreground">
                <span>Need to onboard a campus?</span>
                <button
                  type="button"
                  onClick={() => setView("register")}
                  className="font-semibold text-[#162749] underline decoration-[#B89B63]/60 underline-offset-4 transition-colors hover:text-[#1E447A] hover:decoration-[#1E447A] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#1E447A]/30 dark:text-[#E2EAF7] dark:decoration-[#C9AD74]/60 dark:hover:text-white cursor-pointer"
                >
                  Register institution
                </button>
              </div>
            </div>
          )}
        </div>

        <LoginFooter onOpenSupport={openSupport} onOpenPrivacy={openPrivacy} />
      </main>

      <AuthHelpModal
        topic={helpTopic}
        onClose={closeHelp}
        institution={institution}
        onUseDemoAccount={fillDemoAccount}
      />
    </div>
  );
}
