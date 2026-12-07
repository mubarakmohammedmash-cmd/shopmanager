# Backend configuration

## Persistent database on Render

The backend stores its SQLite database in the file configured by `DB_PATH`. Render's service filesystem is temporary, so the database must be on a persistent disk. In the existing backend web service settings:

1. Add a persistent disk mounted at `/var/data`.
2. Set `DB_PATH` to `/var/data/shop.db`.
3. Apply the disk and environment changes, then deploy/restart the service.

The server now refuses to start on Render if `DB_PATH` is missing or relative. This prevents a healthy-looking deployment from silently creating an empty database on temporary storage. For local development, the default remains `shop.db`.

The current live backend reports that setup is needed, which means its running database contains no users. Persistence prevents future resets but does not restore accounts or data that are already missing. Restore a backup to `/var/data/shop.db` before restarting if one is available; otherwise, configure the disk first and create the manager account again only after the backend starts with the persistent path.

## Super admin

The global user-management dashboard is available only to the existing account whose username is configured in the backend's `SUPER_ADMIN_USERNAME` environment variable. For this deployment, set `SUPER_ADMIN_USERNAME=Mubarak` in the backend service settings, then have that account sign out and back in. Username matching is case-insensitive. The configured username is reserved and cannot be claimed through store signup or staff creation.

The super admin can view users across all stores and disable or reactivate accounts. Disabling an account revokes its active sessions but preserves its sales history. The configured super-admin account cannot be disabled from the dashboard. The role is granted by backend configuration, not by client-supplied account data.
