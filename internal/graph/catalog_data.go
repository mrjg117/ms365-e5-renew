package graph

// The endpoint catalog compiled into the binary, in plain JSON.
const catalogSource = "private"

const catalogJSONData = `
[
 {
  "id": 1,
  "path": "/users",
  "method": "GET",
  "app_only": true,
  "permission": "User.Read.All"
 },
 {
  "id": 2,
  "path": "/me/directReports",
  "method": "GET",
  "app_only": true,
  "permission": "User.Read.All"
 },
 {
  "id": 3,
  "path": "/me/settings",
  "method": "GET",
  "app_only": true,
  "permission": "User.Read.All"
 },
 {
  "id": 4,
  "path": "/me/settings/regionalAndLanguageSettings",
  "method": "GET",
  "beta": true,
  "permission": "User.Read.All"
 },
 {
  "id": 5,
  "path": "/me/insights/shared",
  "method": "GET",
  "app_only": true,
  "permission": "Sites.Read.All"
 },
 {
  "id": 6,
  "path": "/me/insights/trending",
  "method": "GET",
  "app_only": true,
  "permission": "Sites.Read.All"
 },
 {
  "id": 7,
  "path": "/me/insights/used",
  "method": "GET",
  "app_only": true,
  "permission": "Sites.Read.All"
 },
 {
  "id": 8,
  "path": "/groups",
  "method": "GET",
  "app_only": true,
  "permission": "Directory.Read.All"
 },
 {
  "id": 9,
  "path": "/me/memberOf",
  "method": "GET",
  "app_only": true,
  "permission": "Directory.Read.All"
 },
 {
  "id": 10,
  "path": "/me/calendars",
  "method": "GET",
  "app_only": true,
  "permission": "Calendars.Read"
 },
 {
  "id": 11,
  "path": "/me/calendar/events",
  "method": "GET",
  "app_only": true,
  "permission": "Calendars.Read"
 },
 {
  "id": 12,
  "path": "/me/calendarGroups",
  "method": "GET",
  "app_only": true,
  "permission": "Calendars.Read"
 },
 {
  "id": 13,
  "path": "/me/presence",
  "method": "GET",
  "permission": "Presence.Read.All"
 },
 {
  "id": 14,
  "path": "/solutions/bookingCurrencies",
  "method": "GET",
  "app_only": true,
  "permission": "BookingsAppointment.ReadWrite.All"
 },
 {
  "id": 15,
  "path": "/me/drives",
  "method": "GET",
  "app_only": true,
  "permission": "Files.Read.All"
 },
 {
  "id": 16,
  "path": "/me/drive/root/children",
  "method": "GET",
  "app_only": true,
  "permission": "Files.Read.All"
 },
 {
  "id": 17,
  "path": "/me/drive/sharedWithMe",
  "method": "GET",
  "app_only": true,
  "permission": "Files.Read.All"
 },
 {
  "id": 18,
  "path": "/me/drive/following",
  "method": "GET",
  "permission": "Files.Read.All"
 },
 {
  "id": 19,
  "path": "/me/drive/root:/ms365-e5-renew/heartbeat.txt:/content",
  "method": "PUT",
  "app_only": true,
  "permission": "Files.ReadWrite.All"
 },
 {
  "id": 20,
  "path": "/me/messages",
  "method": "GET",
  "app_only": true,
  "permission": "Mail.Read"
 },
 {
  "id": 21,
  "path": "/me/mailFolders",
  "method": "GET",
  "app_only": true,
  "permission": "Mail.Read"
 },
 {
  "id": 22,
  "path": "/me/mailFolders/inbox/messageRules",
  "method": "GET",
  "app_only": true,
  "permission": "MailboxSettings.Read"
 },
 {
  "id": 23,
  "path": "/me/inferenceClassification/overrides",
  "method": "GET",
  "app_only": true,
  "permission": "Mail.Read"
 },
 {
  "id": 24,
  "path": "/me/people",
  "method": "GET",
  "permission": "People.Read.All"
 },
 {
  "id": 25,
  "path": "/me/contacts",
  "method": "GET",
  "app_only": true,
  "permission": "Contacts.Read"
 },
 {
  "id": 26,
  "path": "/me/contactFolders",
  "method": "GET",
  "app_only": true,
  "permission": "Contacts.Read"
 },
 {
  "id": 27,
  "path": "/me/outlook/masterCategories",
  "method": "GET",
  "app_only": true,
  "permission": "MailboxSettings.Read"
 },
 {
  "id": 28,
  "path": "/me/followedSites",
  "method": "GET",
  "app_only": true,
  "permission": "Sites.Read.All"
 },
 {
  "id": 29,
  "path": "/me/planner",
  "method": "GET",
  "permission": "Group.Read.All"
 },
 {
  "id": 30,
  "path": "/me/planner/favoritePlans",
  "method": "GET",
  "beta": true,
  "permission": "Group.Read.All"
 },
 {
  "id": 31,
  "path": "/me/planner/recentPlans",
  "method": "GET",
  "beta": true,
  "permission": "Group.Read.All"
 },
 {
  "id": 32,
  "path": "/me/planner/tasks",
  "method": "GET",
  "permission": "Group.Read.All"
 },
 {
  "id": 33,
  "path": "/me/joinedTeams",
  "method": "GET",
  "permission": "Directory.Read.All"
 },
 {
  "id": 34,
  "path": "/me/todo/lists",
  "method": "GET",
  "permission": "Tasks.ReadWrite"
 }
]`

func catalogJSON() ([]byte, error) { return []byte(catalogJSONData), nil }
