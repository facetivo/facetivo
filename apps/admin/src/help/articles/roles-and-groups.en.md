# Configure roles and groups

Roles define the administrative actions an account can perform. Groups organize team workspace membership and can receive grants on datasources and datasets.

## Create a role and set permissions

1. In **Access → Roles**, select **+** (Create role). Enter a role key and display name. If a default content language is set, supply the name in the starred language.
2. Save and reopen the role, then open **Permissions**. Choose and save the actions the role needs, such as managing users, editing model providers, or reading usage analytics.
3. In **Members**, search for the account to assign. You can also change a single account’s role in **Users**. This assignment replaces the account’s existing role.
4. To choose a role for newly created accounts, check **Default for new accounts** under the role’s **Details**. External first-time provisioning can also depend on deployment configuration.

Owner permissions are fixed. After a change, verify the required pages and actions with an account that has the role.

## Create a team workspace and manage members

1. In **Access → Groups**, select **+** (Create group). Enter a name and optional description, then select **Create**.
2. Open the group’s **Members**. Search for accounts to add, or use the remove action on an existing member. Review the pending changes and save.
3. Under **Details**, update the name, description, or team instructions. Team instructions appear in the workspace’s agent and conversation context.
4. To make the group visible more broadly, check **Everyone with an account can see it**. Membership still guides workspace management and data access granted to the group.

## Trace a permission issue

Platform permissions, team membership, and resource access are configured in different places. Use roles for Admin operations, group visibility and membership for workspace entry, and grants for restricted resources. Workbench data admission further determines which authorized data the team can use for analysis.
