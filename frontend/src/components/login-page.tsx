import { useState, useEffect, useCallback, useRef } from "react";
import { useQuery } from "@tanstack/react-query";
import { api, type PublicRole } from "@/lib/api";
import { useAuth } from "@/lib/auth-context";
import type { Role } from "@/lib/mock-data";
import {
  type Institution,
  loadLastInstitutionId,
  saveLastInstitution,
} from "@/lib/institutions";
import {
  type AuthStep,
  type Credentials,
  DEMO_LOGIN_ENABLED,
  getDemoCredentials,
  notifyAuthResult,
  CredentialsForm,
  InstitutionStep,
  LoginFooter,
  LoginHeader,
  LoginShowcase,
  MobileBrand,
  QuickLoginGrid,
  RegisterInstitutionStep,
  RoleRibbon,
} from "@/components/auth";

const NO_ROLES: PublicRole[] = [];

export function LoginPage() {
  const { login } = useAuth();

  const [step, setStep] = useState<AuthStep>("institution");
  const [institution, setInstitution] = useState<Institution>();
  const [remembered, setRemembered] = useState<Institution>();
  const [selectedRole, setSelectedRole] = useState<Role>("admin");
  const [credentials, setCredentials] = useState<Credentials>(() =>
    getDemoCredentials("admin"),
  );
  const [isLoading, setIsLoading] = useState<boolean>(false);
  const [helpOpen, setHelpOpen] = useState<boolean>(false);

  const { data: institutions } = useQuery({
    queryKey: ["institutions"],
    queryFn: api.getInstitutions,
  });

  // The role picker reads the public role list: active roles, nothing of what they grant
  const { data: dbRoles, isLoading: isRolesLoading } = useQuery({
    queryKey: ["public-roles", institution?.id],
    queryFn: () => api.getPublicInstitutionalRoles(institution!.id),
    enabled: !!institution?.id,
  });
  const roles = dbRoles ?? NO_ROLES;

  // localStorage is only available client-side, so resolve the remembered
  // campus after mount — once, when the institution list first loads
  const rememberedResolved = useRef(false);
  useEffect(() => {
    if (!institutions || rememberedResolved.current) return;
    rememberedResolved.current = true;
    const id = loadLastInstitutionId();
    setRemembered(institutions.find((i) => i.id === id));
  }, [institutions]);

  const authenticate = useCallback(
    async (creds: Credentials, quick = false) => {
      setIsLoading(true);
      try {
        notifyAuthResult(await login(creds), quick);
      } finally {
        setIsLoading(false);
      }
    },
    [login],
  );

  // When changing roles, automatically update suggested credentials
  const handleRoleChange = useCallback(
    (role: Role) => {
      setSelectedRole(role);
      setCredentials(getDemoCredentials(role, institution));
    },
    [institution],
  );

  // Roles differ per institution, so keep the selection within the loaded list
  useEffect(() => {
    if (!dbRoles || dbRoles.some((r) => r.slug === selectedRole)) return;
    handleRoleChange(dbRoles[0]?.slug || "admin");
  }, [dbRoles, selectedRole, handleRoleChange]);

  const handleQuickLogin = useCallback(
    (role: Role) => {
      handleRoleChange(role);
      void authenticate(getDemoCredentials(role, institution), true);
    },
    [institution, handleRoleChange, authenticate],
  );

  const handleSignIn = useCallback(
    () => void authenticate(credentials),
    [credentials, authenticate],
  );

  const handleSelectInstitution = useCallback(
    (inst: Institution) => {
      setInstitution(inst);
      setRemembered(inst);
      saveLastInstitution(inst);
      setCredentials(getDemoCredentials(selectedRole, inst));
      setStep("login");
    },
    [selectedRole],
  );

  const forget = useCallback(() => setRemembered(undefined), []);
  const switchInstitution = useCallback(() => setStep("institution"), []);
  const openHelp = useCallback(() => setHelpOpen(true), []);
  const openRegister = useCallback(() => setStep("register-institution"), []);

  return (
    <div className="min-h-screen w-full flex bg-background text-foreground antialiased selection:bg-accent/20">
      <LoginShowcase institution={institution} />

      {/* ── Right Pristine Login Column ── */}
      <div className="flex-1 lg:w-[60%] xl:w-[62%] flex flex-col justify-between p-6 sm:p-8 lg:p-8 xl:p-10 overflow-y-auto">
        <div className="w-full max-w-2xl xl:max-w-3xl mx-auto my-auto py-2 sm:py-4">
          <MobileBrand institution={institution} />

          {step === "register-institution" ? (
            <RegisterInstitutionStep
              onCancel={switchInstitution}
              onSuccess={handleSelectInstitution}
            />
          ) : step === "institution" || !institution ? (
            <InstitutionStep
              remembered={remembered}
              onSelect={handleSelectInstitution}
              onForgetRemembered={forget}
              onRegisterClick={openRegister}
            />
          ) : (
            <div
              key={institution.id}
              className="animate-in fade-in slide-in-from-right-4 duration-300"
            >
              <LoginHeader
                institution={institution}
                roleOptions={roles}
                isLoading={isRolesLoading}
                helpOpen={helpOpen}
                onHelpOpenChange={setHelpOpen}
                onSwitchInstitution={switchInstitution}
              />
              <RoleRibbon
                roles={roles}
                selectedRole={selectedRole}
                onRoleChange={handleRoleChange}
                isLoading={isRolesLoading}
              />
              <CredentialsForm
                institution={institution}
                credentials={credentials}
                roleLabel={roles.find((r) => r.slug === selectedRole)?.name}
                isLoading={isLoading}
                onCredentialsChange={setCredentials}
                onSubmit={handleSignIn}
                onForgotPassword={openHelp}
              />
              {/* Hidden for now; when restored it stays behind the demo-login flag:
              {DEMO_LOGIN_ENABLED && (
                <QuickLoginGrid
                  roleOptions={roles}
                  selectedRole={selectedRole}
                  isLoading={isLoading}
                  onQuickLogin={handleQuickLogin}
                />
              )} */}
            </div>
          )}
        </div>

        <LoginFooter institution={institution} onOpenHelp={openHelp} />
      </div>
    </div>
  );
}
