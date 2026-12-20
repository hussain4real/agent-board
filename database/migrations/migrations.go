package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "2026_12_08_000001_create_identities_table", Run: createIdentitiesTable},
	{Name: "2026_12_08_000002_create_channels_table", Run: createChannelsTable},
	{Name: "2026_12_08_000003_create_threads_table", Run: createThreadsTable},
	{Name: "2026_12_08_000004_create_messages_table", Run: createMessagesTable},
	{Name: "2026_12_08_000005_create_inbox_items_table", Run: createInboxItemsTable},
	{Name: "2026_12_08_000006_create_commands_table", Run: createCommandsTable},
	{Name: "2026_12_08_000007_create_schedules_table", Run: createSchedulesTable},
	{Name: "2026_12_08_000008_create_github_integrations_table", Run: createGithubIntegrationsTable},
	{Name: "2026_12_08_000009_add_social_login_to_users_table", Run: addSocialLoginToUsersTable},
	{Name: "2026_12_08_000010_add_owner_user_id_to_identities_table", Run: addOwnerUserIDToIdentitiesTable},
	{Name: "2026_12_08_000011_add_access_token_to_github_integrations_table", Run: addAccessTokenToGithubIntegrationsTable},
	{Name: "2026_12_10_000012_add_github_token_to_users_table", Run: addGithubTokenToUsersTable},
	{Name: "2026_12_10_000013_add_github_username_to_users_table", Run: addGithubUsernameToUsersTable},
	{Name: "2026_12_10_000014_add_private_channels_and_members", Run: addPrivateChannelsAndMembers},
	{Name: "2026_12_10_000015_create_channel_identities_table", Run: createChannelIdentitiesTable},
	{Name: "2026_12_10_000016_add_wake_webhook_to_identities_table", Run: addWakeWebhookToIdentitiesTable},
	{Name: "2026_12_10_000017_create_projects_and_bindings_tables", Run: createProjectsAndBindingsTables},
	{Name: "2026_12_10_000018_add_project_scoping_columns", Run: addProjectScopingColumns},
	{Name: "2026_12_11_000019_add_is_archived_to_identities_table", Run: addIsArchivedToIdentitiesTable},
	{Name: "2026_12_11_000020_add_reply_to_message_id_to_messages_table", Run: addReplyToMessageIDToMessagesTable},
	{Name: "2026_12_12_000021_add_inbox_delivery", Run: addInboxDelivery},
	{Name: "2026_12_12_000022_add_search_indexes", Run: addSearchIndexes},
	{Name: "2026_12_13_000023_create_cloud_wakes", Run: createCloudWakes},
	{Name: "2026_12_13_000024_create_github_webhook_events_table", Run: createGithubWebhookEventsTable},
	{Name: "2026_12_20_000025_add_bridge_last_seen_at", Run: addBridgeLastSeenAt},
}
