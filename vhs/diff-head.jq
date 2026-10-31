# Turns the project's plan into a pull request's plan for diff.tape, so the
# recording shows one change in each section: the monthly budget the base plan
# deletes is kept, the analytics export batch size is raised, and a new station
# store's opening hours are added.
.resource_changes |= map(
  if .address == "aws_budgets_budget.monthly" then
    .change.actions = ["no-op"] | .change.after = .change.before
  elif .address == "module.analytics.aws_lambda_event_source_mapping.export_orders" then
    .change.after.batch_size = 25
  else . end
)
| .resource_changes += [
    .resource_changes[]
    | select(.index == "airport")
    | .address |= sub("airport"; "station")
    | .index = "station"
  ]
