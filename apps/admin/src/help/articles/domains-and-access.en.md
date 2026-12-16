# Organize data domains and grant access

Use business data domains to group datasets that may be queried together, then choose who can query them. Each domain is tied to one physical connection.

## Create a domain and assign datasets

1. In **Datasets**, select the folder with a plus sign (**New domain**). Enter a business name and description, choose the datasource, and select **Create**. A domain’s datasource is set at creation.
2. Create or open a dataset and choose its domain in **Source → Data domain**. The dataset uses the domain’s datasource. Choose **Standalone dataset** to publish a wide table for queries against that dataset alone.
3. In Workbench, choose the common domain before querying multiple distinct datasets. Every reference must come from that domain, including references in joins, CTEs, and subqueries. A single-dataset query can leave the domain unset.

Before moving an existing dataset, check its dependent queries and inherited access. To remove a domain, move its datasets out, then delete the empty domain from **Edit domain**.

## Grant access to people or groups

- **Grant individual dataset access.** In the dataset’s **Access** tab, turn on **Access**, add users or groups, and save.
- **Grant domain access.** Select a domain and choose the key icon (**Domain access**). Use the person with a plus sign to find and select people or groups, then save. The grant covers current and future restricted datasets in the domain. Individual dataset grants still apply.
- Standalone datasets use their own access settings. Moving a dataset out of a domain removes inherited access from that domain and keeps any direct grants on the dataset.

Verify access as the intended account in the space where it will be used. Team grants and personal grants apply to different workspace contexts.

## Troubleshoot missing datasets or joins

1. **Missing in a team workspace.** Check the team’s grant on the dataset or domain, then check its data admission in Workbench settings.
2. **Missing only for an agent.** Check whether the agent inherits the team’s scope or uses its own analysis scope. Custom scopes still require the team to have access to the resources.
3. **Available by itself and unavailable in a join.** Check the domain of every referenced dataset and the domain selected for the query. Two standalone datasets on the same datasource still need a shared domain to be used in a multi-dataset query.
