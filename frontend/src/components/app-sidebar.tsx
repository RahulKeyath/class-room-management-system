import { Link, useRouterState } from "@tanstack/react-router";
import { useMemo } from "react";
import { LayoutDashboard, School, LogOut } from "lucide-react";

import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar";
import { useAuth } from "@/lib/auth-context";
import { PLATFORM_NAME } from "@/components/auth/auth-constants";
import { navFor } from "@/modules/dashboard/feature-catalog";
import { isNavItemActive } from "@/components/nav-utils";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";

type NavItem = { title: string; url: string; icon: typeof LayoutDashboard };

/**
 * The sidebar's links: the dashboard, then every page the account's role
 * grants access to (FEATURE_REGISTRY), grouped, so any role, standard or
 * custom, sees exactly the pages it may open.
 */
function useNavGroups(): { label: string; items: NavItem[] }[] {
  const { permissions } = useAuth();
  return useMemo(
    () => [
      {
        label: "Overview",
        items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
      },
      ...navFor(permissions).map((group) => ({
        label: group.label,
        items: group.items.map((r) => ({
          title: r.nav.label,
          url: r.path,
          icon: r.nav.icon,
        })),
      })),
    ],
    [permissions],
  );
}

export function AppSidebar() {
  const { logout, user } = useAuth();
  const groups = useNavGroups();
  const currentPath = useRouterState({ select: (r) => r.location.pathname });
  const isActive = (url: string) => isNavItemActive(url, currentPath);

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="border-b border-sidebar-border">
        <div className="flex items-center gap-2 px-2 py-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-md bg-sidebar-primary text-sidebar-primary-foreground shrink-0">
            <School className="h-5 w-5" />
          </div>
          <div className="flex flex-col group-data-[collapsible=icon]:hidden">
            <span className="text-sm font-semibold text-sidebar-foreground truncate">
              {user.institution?.name ?? PLATFORM_NAME}
            </span>
            <span className="text-xs text-sidebar-foreground/60">
              {user.institution ? PLATFORM_NAME : "Institutional Portal"}
            </span>
          </div>
        </div>
      </SidebarHeader>

      <SidebarContent>
        {groups.map((group) => (
          <SidebarGroup key={group.label}>
            <SidebarGroupLabel>{group.label}</SidebarGroupLabel>
            <SidebarGroupContent>
              <SidebarMenu>
                {group.items.map((item) => (
                  <SidebarMenuItem key={item.url}>
                    <SidebarMenuButton
                      asChild
                      isActive={isActive(item.url)}
                      tooltip={item.title}
                    >
                      <Link to={item.url}>
                        <item.icon className="h-4 w-4" />
                        <span>{item.title}</span>
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                ))}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        ))}
      </SidebarContent>

      <SidebarFooter className="border-t border-sidebar-border gap-2">
        <div className="flex items-center justify-between px-2 py-2">
          <div className="flex items-center gap-2 min-w-0">
            <Avatar className="h-8 w-8 shrink-0">
              <AvatarFallback className="bg-sidebar-primary text-sidebar-primary-foreground text-xs font-semibold">
                {user.avatar}
              </AvatarFallback>
            </Avatar>
            <div className="flex flex-col min-w-0 group-data-[collapsible=icon]:hidden">
              <span className="text-sm font-medium text-sidebar-foreground truncate">
                {user.name}
              </span>
              <span className="text-xs text-sidebar-foreground/60 truncate">
                {user.title}
              </span>
            </div>
          </div>
          <button
            type="button"
            onClick={logout}
            title="Sign out of portal"
            className="p-1.5 rounded-md text-sidebar-foreground/60 hover:text-destructive hover:bg-sidebar-accent transition-colors group-data-[collapsible=icon]:hidden shrink-0"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </SidebarFooter>
    </Sidebar>
  );
}
