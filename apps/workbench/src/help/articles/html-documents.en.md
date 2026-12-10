# Read and create interactive HTML documents

An HTML document can render an exported report or an interactive page. A report author can connect controls and charts to live dataset queries. Readers use the existing controls on the published page.

## Create and check a report

1. Select **Documents → New page → HTML page**. Paste the source of the report or ask a document-enabled Agent to produce a draft in the current space.
2. Open **Preview**. If the report needs scripts, review the confirmation and enable them only for a page or workspace you trust.
3. Exercise the report’s controls. For a shared region or date filter, change its value and check that each intended chart updates.
4. Publish from the editor. Confirm that an intended reader can open the page and query the data with their own permissions.

For draft and audience settings, see [Edit and publish documents](./documents).

## How shared filters work

A shared filter is defined on the page. Its script maps the control value to allowed filter columns and decides which charts update. If two charts use the same grouped result, query once and reuse those rows. If they need different results, make separate calls and give each a useful label.

Use the document’s `facetivo.ask` bridge for live Dataset SQL. For example, `facetivo.ask('SELECT COUNT(*) AS orders FROM orders', { label: 'Order total' })` returns columns and rows available to the current reader. Copy the actual SQL reference from the dataset catalog. Pass `domainId` for approved same-domain joins. A chart author should handle empty results, failed queries, and stale responses when readers switch filters quickly.

For a long query, call `facetivo.submit(sql, { label, domainId })` to get a `runId`, then call `facetivo.poll(runId)` to read its status. Repeat after a delay while it is queued or running. Read `answer` on success or `error` on failure. After receiving either, call `facetivo.release(runId)` to discard the temporary job.

## When a chart is blank

Check script permission, dataset access, and the query error shown in the document. Copy the details if you need to ask the author or Agent for help. A preview that works for an author may still need data access granted to the reader.
