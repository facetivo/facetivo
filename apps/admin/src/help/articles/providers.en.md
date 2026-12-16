# Connect a model provider

Add an OpenAI-compatible or AWS Bedrock endpoint in **Providers**, configure its models, and verify that they are available in Workbench.

## Configure the connection

1. In **Providers**, select **+** (New provider). In **Connection**, enter the name and slug and choose the endpoint type.
2. For **OpenAI-compatible**, enter the base URL and API key if required. Use the API root for the endpoint. Model discovery appends `/models` to it.
3. For **AWS Bedrock**, enter the region. Leaving **Endpoint override** blank uses the region’s default Bedrock address. Authentication uses the deployment’s AWS credential chain.
4. When editing an existing connection, leave the API key blank to keep the stored key. Enter a new key to rotate it.

## Add and verify models

1. In **Models**, enter the model ID the provider accepts and select **+** (Add model). With the required permission, use the refresh icon (**Discover**) to load the list from the configured endpoint.
2. Set the model’s purpose to **Chat** to offer it in Workbench. Use **Utility** for models reserved for internal tasks. Confirm that the models you need and their provider are enabled.
3. Set the display name, context options, maximum output, reasoning options, and image support based on what the model can handle. To send images in Workbench, enable image input for a model that supports it.
4. Save the provider and reopen it. On the **Connection** tab, select the pulse icon (**Test saved connection**). Open the Workbench model picker and send one test message.

## Configure the conversation title model

Select the gear icon (**Conversation titles**) in the Providers toolbar. Select the provider and model and save. This setting controls automatically generated conversation titles. Leaving it unset uses the platform’s title fallback.

## A model is missing in Workbench

Check that the model has the **Chat** purpose and that the model and its provider are enabled. Then check the base URL, credentials, and model ID. Discovery checks that the endpoint can list models. A conversation checks that the model can answer. Before disabling a model, review agents and conversation title settings that use it.
