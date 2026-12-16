# Create and maintain users

Use **Users** to create accounts, update profiles, assign roles, and suspend access. The deployment determines how accounts sign in.

## Create an account

1. In **Users**, select **+** (Add user). Enter a name and username. A username has at least three characters, begins with a lowercase letter or digit, and can contain lowercase letters, digits, periods, underscores, and hyphens.
2. Enter the credential for your deployment. Password sign-in requires an initial password of at least eight characters. When manually creating an account for external sign-in, enter the actual **Directory subject** supplied by the issuer.
3. Choose a role and status, then create the user. Open the user’s account to verify the assigned role and status.
4. Verify sign-in with the new account. On a password deployment, the user must change the initial password when first signing in with it.

An external identity deployment can also create accounts on a first eligible sign-in. Facetivo stores account roles, status, and team membership.

## Change a role or status

Select the user’s name to open their account drawer. Edit the profile or access details, then choose **Save**. The list can be filtered by status and role.

Set the account to **Suspended** to pause access. Return it to **Active** to restore access. Which accounts you can edit and which roles you can assign depend on your management permissions and role hierarchy.

## Reset a password

On a password deployment, select the key icon (**Set a new password**) in the user’s row. Enter and confirm the password. The user must replace it on their next sign-in. For an external identity deployment, manage passwords in the identity system.

## Troubleshoot a user’s access

- Confirm the user signed in to the correct deployment and their account status allows access.
- If only an Admin action is unavailable, check the account’s role under **Access → Roles → Permissions**.
- If the user cannot enter a Workbench team workspace, check **Access → Groups → Members**. If they can enter and cannot query data, check data grants and the team’s data admission.
