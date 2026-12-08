import { Outlet, useRouterState } from "@tanstack/react-router";
import { SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { AppSidebar } from "@/components/app-sidebar";
import { AuthProvider, useAuth } from "@/lib/auth-context";
import { LogOut } from "lucide-react";
import { Button } from "@/components/ui/button";
import { LoginPage } from "@/components/login-page";
import { QuickJump } from "@/components/quick-jump";
import { NotificationBell } from "@/modules/announcements/components/notification-bell";
import { toast } from "sonner";

function HeaderBar() {
  const { user, logout } = useAuth();

  const handleLogout = () => {
    const portal = user.institution?.shortName ?? "the";
    logout();
    toast.info(`Signed out of ${portal} portal`, {
      description: "You have returned to the login screen.",
    });
  };

  return (
    <header className="sticky top-0 z-30 flex h-14 items-center gap-3 border-b bg-card/80 backdrop-blur px-4">
      <SidebarTrigger />
      {/* Every page and task the role may open, from anywhere */}
      <div className="flex min-w-0 flex-1 items-center">
        <QuickJump />
      </div>
      <div className="ml-auto flex items-center gap-2 sm:gap-3">
        {/* Shown to accounts that receive notifications; polls its count */}
        <NotificationBell />
        <div className="hidden sm:flex flex-col text-right leading-tight">
          <span className="text-sm font-medium">{user.name}</span>
          <span className="text-xs text-muted-foreground">{user.title}</span>
        </div>
        <Button
          variant="outline"
          size="sm"
          onClick={handleLogout}
          className="h-8 gap-1.5 text-xs text-muted-foreground hover:text-destructive hover:border-destructive/40"
          title="Sign out of portal"
        >
          <LogOut className="h-3.5 w-3.5" />
          <span className="hidden sm:inline">Sign Out</span>
        </Button>
      </div>
    </header>
  );
}

function AuthenticatedApp() {
  const { isAuthenticated, isInitializing } = useAuth();
  const pathname = useRouterState({ select: (s) => s.location.pathname });

  // Avoid flashing the login page while a stored session is being restored
  if (isInitializing) {
    return <div className="min-h-screen bg-background" />;
  }

  // If not authenticated or explicitly on /login route, show the full-screen Login Page
  if (!isAuthenticated || pathname === "/login") {
    return <LoginPage />;
  }

  return (
    <SidebarProvider>
      <div className="min-h-screen flex w-full bg-background">
        <AppSidebar />
        <div className="flex-1 flex flex-col min-w-0">
          <HeaderBar />
          <main className="flex-1 p-4 md:p-6 lg:p-8">
            <Outlet />
          </main>
        </div>
      </div>
    </SidebarProvider>
  );
}

export function AppShell() {
  return (
    <AuthProvider>
      <AuthenticatedApp />
    </AuthProvider>
  );
}
