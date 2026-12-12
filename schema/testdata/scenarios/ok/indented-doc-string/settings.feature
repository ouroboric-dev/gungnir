Feature: A nested body

  @api @S01
  Scenario: The body keeps its own indentation
    When I call "updateSettings" with:
        """
        {
          "theme": "dark",

          "tags": ["a", "b"]
      }
        }
        """
    Then the answer is 200
