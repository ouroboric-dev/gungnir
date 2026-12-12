Feature: Notes
  @api @S01
  Scenario: A note holds three quotes twice
    When I call "addNote" with:
      """
      \"\"\" and \"\"\"
      """
