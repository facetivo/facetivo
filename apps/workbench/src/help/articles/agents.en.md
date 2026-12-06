# Create and configure an Agent

An Agent combines a model, instructions, and selected capabilities for a recurring kind of work. Configure it in the workspace where people will use it.

## Create and try an Agent

1. Open **Agents** and select **New agent**.
2. In the configuration, enter a name and description. Add realistic **Conversation starters**, write the instructions, and pick a model.
3. Use language tabs to localize the name, description, and starters together. The tab marked with a star is the default content language. Supply a name there when a platform default is configured. Agent instructions are shared across languages.
4. Select **Save**, then **Start chat**. Try one starter and one real task that uses data or a tool.

## Configure tools and scope

Open **Tools** to manage built-in capabilities. Turn off **All tools** to pick the specific built-ins this Agent needs. Use **Choose external tools** to add individual published operations from this workspace. External operations are selected separately.

Under **Settings**, use **Handbook defaults** to adjust the space’s instructions for this Agent. Where available, configure **Analysis scope**, Prometheus metric patterns, or **Outbound channels**. A team Agent can inherit the team’s analysis scope or use its own selection of authorized datasets and domains.

## Give others access

Use the Agent’s sharing settings to choose the audience or grant access. A shared Agent opens read-only for its users. Its owner maintains the core configuration, and each run checks the account using it.

If later edits are absent from an earlier conversation, start a new chat to test the newly saved configuration. Conversations retain the settings they began with. If an external operation is missing, confirm it is published in the same workspace and selected in the Agent.
