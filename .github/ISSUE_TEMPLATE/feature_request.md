name: Feature request
about: Suggest a new resource type or behavior
labels: [enhancement]
body:
  - type: textarea
    id: problem
    attributes:
      label: What are you trying to declare?
      description: The system state you want, and what's awkward today.
    validations:
      required: true
  - type: textarea
    id: proposal
    attributes:
      label: Proposed API
      description: e.g. `fest.Sysctl("kernel.foo=1")` — sketch the declaration you'd like to write.
    validations:
      required: false
