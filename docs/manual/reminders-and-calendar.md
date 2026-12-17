# Reminders and calendar

## Make a reminder

1. **Add** → **Reminder**.
2. Write what it is about.
3. Choose **In 1 hour**, **Today 6 PM**, **Tomorrow 10 AM** or **Mon 10 AM**, or pick a date and time.
4. **Save**.

You get a notification 10 minutes before and at the time. To change the 10 minutes on Linux, see [Settings](settings.md#the-settings-file-linux).

**Done:** select the circle next to the reminder on **Today**. A wrong tap? Select **Undo** in the message.

**Late:** reminders that you didn't finish stay at the top of Today, in red.

## Make a meeting

1. **Add** → **Meeting**.
2. Give it a name and a time.
3. **With** and **Link** are optional. With a link, the open meeting has a **Join** button that opens the call.
4. **Save**.

The meeting has an agenda, notes and action items to fill in. Open action items show on the project's page. A meeting is never late: one hour after its start it counts as over.

## The calendar

![A month in the Days tab, and one day with its meetings and reminders](img/days.webp)

Open **Days**. A red dot is a meeting, an orange dot a reminder, a grey dot a note. Select a day to see it. **List** shows all days of the month that have something. **+ meeting** and **+ reminder** add something on the chosen day.

## See it in your calendar app

Open **Settings** → **Calendar**.

- **A calendar app on this computer** (GNOME Calendar, Thunderbird): select **Copy link** and subscribe to that address. It updates by itself while ONISM is unlocked. Only this computer can open it.
- **Google Calendar:** select **Download .ics** and import the file at calendar.google.com → Settings → Import & export. Import again later for new things.

The calendar has titles, times and links. It has no notes and no passwords.

> Google then knows those titles and times. ONISM can't protect what you give to another service.

## The morning summary (phone)

At 8 in the morning the phone shows one notification: today's meetings and reminders, bills in the next week, and what happened to your servers at night. When there is nothing to say, there is no notification. The same summary is at the top of Today.

## No notification?

- **On Linux:** install the notification helper. See [Install on Linux](../INSTALL-LINUX.md#optional-helpers).
- **On Android:** allow notifications and set the battery to **Unrestricted**. See [Good settings](../INSTALL-ANDROID.md#good-settings).
- **After the computer starts,** unlock ONISM once. Before that, it doesn't know your reminders.
- **A reminder in a workspace with its own passphrase** never notifies. Keep reminders in a normal workspace.
