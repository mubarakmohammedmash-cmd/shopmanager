# Backend configuration

## Persistent database on Render

The backend stores its SQLite database in the file configured by `DB_PATH`. Render's service filesystem is temporary, so the database must be on a persistent disk. In the existing backend web service settings:

1. Add a persistent disk mounted at `/var/data`.
2. Set `DB_PATH` to `/var/data/shop.db`.
3. Apply the disk and environment changes, then deploy/restart the service.

The server now refuses to start on Render if `DB_PATH` is missing or relative. This prevents a healthy-looking deployment from silently creating an empty database on temporary storage. For local development, the default remains `shop.db`.

The current live backend reports that setup is needed, which means its running database contains no users. Persistence prevents future resets but does not restore accounts or data that are already missing. Restore a backup to `/var/data/shop.db` before restarting if one is available; otherwise, configure the disk first and create the manager account again only after the backend starts with the persistent path.

## AI assistant

The in-app assistant uses Gemini for text questions, image and document analysis, optional web search, and shop-specific tools. Configure these environment variables on the backend:

- `GEMINI_API_KEY` — required. Keep this secret on the server; never put it in a frontend environment variable.
- `GOOGLE_API_KEY` — alternative if `GEMINI_API_KEY` is not set.
- `GEMINI_MODEL` — optional. Defaults to `gemini-3.5-flash-lite`.

The assistant sends recent text chat messages to Gemini. Image and document attachments (up to 3 files, 4 MB each) and explicitly requested web searches use Gemini's generate-content API. Supported attachments include common image formats, PDF, text, spreadsheets, and Office documents.

Requests are authenticated and store-scoped. Shop data is provided only when the assistant calls an enabled read tool. Sales representatives only receive their own sales and do not receive product costs or profit figures. The assistant can create a daily sales chart from permitted sales data, navigate to screens available to the signed-in role, and prepare a product draft. It does not save the draft: a manager must review and explicitly choose **Confirm and add**. Other writes, including sales, payments, and voids, are not available through the assistant.

Uploaded files and messages are sent to Gemini for processing. Gemini usage is subject to Google's API pricing and quotas. For local development, add `GEMINI_API_KEY=your-key-here` to a `.env` file in the project root, or export it in the terminal before starting the server. For deployment, configure it in the backend service's environment settings.

## Super admin

The global user-management dashboard is available only to the existing account whose username is configured in the backend's `SUPER_ADMIN_USERNAME` environment variable. For this deployment, set `SUPER_ADMIN_USERNAME=Mubarak` in the backend service settings, then have that account sign out and back in. Username matching is case-insensitive. The configured username is reserved and cannot be claimed through store signup or staff creation.

The super admin can view users across all stores and disable or reactivate accounts. Disabling an account revokes its active sessions but preserves its sales history. The configured super-admin account cannot be disabled from the dashboard. The role is granted by backend configuration, not by client-supplied account data.
