name: Bug report
about: Something behaves incorrectly
labels: [bug]
body:
  - type: textarea
    id: description
    attributes:
      label: What happened?
      description: Include the command you ran and its full output.
    validations:
      required: true
  - type: input
    id: version
    attributes:
      label: fest version
      description: Output of `fest version`, plus how you built it (go run, go install, replace directive).
    validations:
      required: true
  - type: textarea
    id: expectations
    attributes:
      label: What did you expect?
    validations:
      required: true
