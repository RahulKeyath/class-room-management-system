import { Inbox, Megaphone } from "lucide-react";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useAuth } from "@/lib/auth-context";
import { hasCapability } from "@/lib/permissions";
import { BroadcastStudio } from "./broadcast-studio";
import { NotificationsInbox } from "./notifications-inbox";

/**
 * The announcements page: every account's inbox and, for an account that
 * may send, the broadcast studio. What each part offers follows the
 * account's permissions, never its role.
 */
export function AnnouncementsCenter() {
  const { permissions } = useAuth();
  const canSend = hasCapability(permissions, "sendAnnouncements");
  const canManage = hasCapability(permissions, "manageAnnouncements");

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="min-w-0">
        <h1 className="text-2xl font-bold tracking-tight text-foreground">
          Announcements
        </h1>
        <p className="text-sm text-muted-foreground">
          {canManage
            ? "Notices from school and alerts for you, and every broadcast the institution sends."
            : canSend
              ? "Notices and alerts for you, and the announcements you send to your classes."
              : "Notices from school, released results and attendance alerts."}
        </p>
      </div>

      {canSend ? (
        <Tabs defaultValue="inbox" className="space-y-4">
          <TabsList>
            <TabsTrigger value="inbox" className="gap-1.5">
              <Inbox className="h-4 w-4" /> Inbox
            </TabsTrigger>
            <TabsTrigger value="studio" className="gap-1.5">
              <Megaphone className="h-4 w-4" /> Broadcast Studio
            </TabsTrigger>
          </TabsList>
          <TabsContent value="inbox">
            <NotificationsInbox />
          </TabsContent>
          <TabsContent value="studio">
            <BroadcastStudio canManage={canManage} />
          </TabsContent>
        </Tabs>
      ) : (
        <NotificationsInbox />
      )}
    </div>
  );
}
