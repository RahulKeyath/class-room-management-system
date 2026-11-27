import { Link, useRouterState } from "@tanstack/react-router";
import {
  LayoutDashboard,
  Users,
  GraduationCap,
  CalendarCheck,
  CalendarDays,
  Trophy,
  TrendingUp,
  BookOpen,
  School,
  LogOut,
  ShieldCheck,
} from "lucide-react";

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
import { useRole } from "@/lib/role-context";
import { useAuth } from "@/lib/auth-context";
import type { Role } from "@/lib/mock-data";
import { PLATFORM_NAME } from "@/components/auth/auth-constants";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";

type NavItem = { title: string; url: string; icon: typeof LayoutDashboard };

// Previewing another role's portal is a development aid. The server enforces
// every permission regardless, but production builds leave the switcher out.
const ROLE_SWITCHER_ENABLED = import.meta.env.DEV;

const NAV_BY_ROLE: Record<Role, { label: string; items: NavItem[] }[]> = {
  admin: [
    {
      label: "Overview",
      items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
    },
    {
      label: "Management",
      items: [
        { title: "Students", url: "/students", icon: GraduationCap },
        { title: "Staff", url: "/staff", icon: Users },
        { title: "Attendance", url: "/attendance", icon: CalendarCheck },
        { title: "Roles", url: "/roles", icon: ShieldCheck },
        { title: "Academics", url: "/academics", icon: School },
        { title: "Timetable", url: "/timetable", icon: CalendarDays },
      ],
    },
    {
      label: "Academics",
      items: [
        { title: "Results", url: "/results", icon: Trophy },
        { title: "Performance", url: "/performance", icon: TrendingUp },
        { title: "Syllabus", url: "/syllabus", icon: BookOpen },
      ],
    },
  ],
  teacher: [
    {
      label: "Overview",
      items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
    },
    {
      label: "Classroom",
      items: [
        { title: "My Students", url: "/students", icon: GraduationCap },
        { title: "Attendance", url: "/attendance", icon: CalendarCheck },
        { title: "Timetable", url: "/timetable", icon: CalendarDays },
      ],
    },
    {
      label: "Academics",
      items: [
        { title: "Results", url: "/results", icon: Trophy },
        { title: "Performance", url: "/performance", icon: TrendingUp },
        { title: "Syllabus", url: "/syllabus", icon: BookOpen },
      ],
    },
  ],
  student: [
    {
      label: "Overview",
      items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
    },
    {
      label: "My Studies",
      items: [
        { title: "Timetable", url: "/timetable", icon: CalendarDays },
        { title: "Attendance", url: "/attendance", icon: CalendarCheck },
        { title: "Results", url: "/results", icon: Trophy },
        { title: "Performance", url: "/performance", icon: TrendingUp },
        { title: "Syllabus", url: "/syllabus", icon: BookOpen },
      ],
    },
  ],
  parent: [
    {
      label: "Overview",
      items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
    },
    {
      label: "Ward Portal",
      items: [
        { title: "Attendance", url: "/attendance", icon: CalendarCheck },
        { title: "Timetable", url: "/timetable", icon: CalendarDays },
        { title: "Results", url: "/results", icon: Trophy },
        { title: "Performance", url: "/performance", icon: TrendingUp },
        { title: "Syllabus", url: "/syllabus", icon: BookOpen },
      ],
    },
  ],
  staff: [
    {
      label: "Overview",
      items: [{ title: "Dashboard", url: "/", icon: LayoutDashboard }],
    },
    {
      label: "Operations",
      items: [
        { title: "Attendance", url: "/attendance", icon: CalendarCheck },
        { title: "Timetable", url: "/timetable", icon: CalendarDays },
        { title: "Students", url: "/students", icon: GraduationCap },
        { title: "Staff Directory", url: "/staff", icon: Users },
        { title: "Academics", url: "/academics", icon: School },
      ],
    },
    {
      label: "Academics",
      items: [
        { title: "Results", url: "/results", icon: Trophy },
        { title: "Performance", url: "/performance", icon: TrendingUp },
        { title: "Syllabus", url: "/syllabus", icon: BookOpen },
      ],
    },
  ],
};

export function AppSidebar() {
  const { role, setRole } = useRole();
  const { logout, user } = useAuth();
  const currentPath = useRouterState({ select: (r) => r.location.pathname });
  const isActive = (url: string) =>
    url === "/" ? currentPath === "/" : currentPath.startsWith(url);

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
        {(NAV_BY_ROLE[role] ?? NAV_BY_ROLE.student.slice(0, 1)).map((group) => (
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
        {ROLE_SWITCHER_ENABLED && (
          <div className="px-2 group-data-[collapsible=icon]:hidden">
            <label className="text-xs text-sidebar-foreground/60 mb-1 block">
              View as (development)
            </label>
            <Select value={role} onValueChange={(v) => setRole(v as Role)}>
              <SelectTrigger className="h-8 bg-sidebar-accent border-sidebar-border text-sidebar-foreground">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="admin">Administrator</SelectItem>
                <SelectItem value="teacher">Teacher</SelectItem>
                <SelectItem value="student">Student</SelectItem>
                <SelectItem value="parent">Parent</SelectItem>
                <SelectItem value="staff">Staff</SelectItem>
              </SelectContent>
            </Select>
          </div>
        )}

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
