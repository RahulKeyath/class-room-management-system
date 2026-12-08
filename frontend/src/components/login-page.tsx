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
    <div className="min-h-screen w-full flex bg-background text-foreground antialiased selection:bg-primary-glow/20">
      {/* Registering is not signing in to anyone yet */}
      <LoginShowcase
        institution={view === "register" ? undefined : institution}
      />

      <main className="flex min-h-screen min-w-0 flex-1 flex-col">
        <div className="flex flex-1 items-center justify-center px-4 py-10 sm:px-8 lg:px-12">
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
            <div className="w-full max-w-md animate-in fade-in duration-300">
              <MobileBrand institution={institution} />

              <header className="mb-7">
                <h1 className="font-serif text-3xl tracking-tight text-foreground">
                  Sign in
                </h1>
                <p className="mt-1.5 text-sm text-muted-foreground">
                  Choose your institution, then use the account it issued you.
                </p>
              </header>

              <div className="rounded-2xl border border-border/80 bg-card/80 p-6 shadow-sm backdrop-blur-sm sm:p-8">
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

              <p className="mt-6 text-center text-xs text-muted-foreground">
                Need to onboard a campus?{" "}
                <button
                  type="button"
                  onClick={() => setView("register")}
                  className="font-medium text-foreground underline-offset-4 hover:underline cursor-pointer"
                >
                  Register institution
                </button>
              </p>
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
