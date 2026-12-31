@v1
Feature: Global settings
  As a developer
  I want a single settings surface for services and runtime versions
  So that configuration stays in one predictable place

  Background:
    Given the daemon is running
    And the settings screen reads directly from config/wharf.json

  Scenario: Changing the global active webserver
    When the user opens Settings and selects "apache" under "Webserver"
    Then the change is written to config/wharf.json
    And the behaviour matches service-management.feature's "Switching the active webserver" scenario

  Scenario: Adding a PHP version
    Given PHP "8.1" and "8.3" are offered
    And PHP "8.2" is present on the machine but not yet offered
    When the user adds PHP "8.2" via Settings → "Add runtime version"
    Then "8.2" is registered along with where it was found
    And "8.2" becomes selectable as a project-level override

    # Downloading a version that is not present is specified in
    # php-runtime.feature, "Downloading a PHP version that is not installed".

  Scenario: Settings screen hides roadmap services in v1
    Given "database" and "mail" are roadmap-only capabilities
    When the user opens Settings in the v1 build
    Then no "MySQL/PostgreSQL" or "Mailpit" page is listed
    And only the "General", "Webserver", "PHP" and "SSL" pages are listed

  Scenario: Settings pages are chosen from a side navigation
    When the user opens Settings
    Then a navigation on the left lists the settings pages
    And choosing a page shows that page alone
    And "General" holds the appearance, the config folder, "About", "Help" and "Reset Wharf…"

  Scenario: General shows the version and a check for updates
    When the user opens Settings on "General"
    Then the version of the running Wharf is shown, as the daemon reports it
    And "Check for updates" can be pressed
    And a note says Wharf only looks for updates when asked

  Scenario: General names the Wharf folder in use
    When the user opens Settings on "General"
    Then "About" shows the Wharf folder the daemon runs against, and can open it
    And a Wharf folder other than ~/Wharf is marked as not the usual one, set by WHARF_ROOT
    # `make gui` runs against build/dev/root and a plain `flutter run` against
    # ~/Wharf; without this the two show different projects for no visible reason.

  Scenario: Copying debug information
    When the user presses "Copy debug information" under "Help"
    Then the version, the operating system and architecture and the Wharf folder are copied as plain text
    And so are the active webserver and the default PHP with their versions, and whether SSL is trusted
    And a confirmation says the debug information was copied
    And nothing is sent anywhere: the user decides where to paste it

  Scenario: Help links to the repository
    When the user opens Settings on "General"
    Then "Help" links to Wharf's repository on GitHub, where issues are reported
    And following the link opens it in the browser

  Scenario: Checking for updates on request
    Given Wharf publishes its releases on GitHub
    When the user presses "Check for updates" under "General"
    Then the daemon asks the public releases API for the newest version and compares it with its own
    And nothing is looked up at start or in the background — only on this press
    And a build number or commit after the version is ignored: 1.2.0+3b2c1ff is 1.2.0
    And a newer release is named under the version, with "Download…"
    And the same version or an older one says Wharf is up to date

  Scenario: A failed update check says to try again later
    Given the releases API cannot be reached, answers with an error, or names no version
    When the user presses "Check for updates"
    Then a notice says Wharf could not look for updates and to try again later
    And no error dialog is shown, and the version shown stays as it was
    # A build without a version ("dev") has nothing to compare: the notice
    # says so instead of claiming an update.

  Scenario: Downloading an update
    Given the check found a newer release with a file for this system
    When the user presses "Download…"
    Then a save dialog proposes the release's file name with its version in it, such as "Wharf-1.2.0-mac.dmg"
    And its ending is this system's: "-mac.dmg", "-linux-x64.AppImage" or "-windows-x64-setup.exe"
    And the daemon downloads it beside the chosen place, and checks it against the release's SHA256SUMS
    And meanwhile a window names the version and shows how much has arrived, as far as GitHub gives the size
    And hiding that window leaves the download running
    And only a file that matches is moved to the chosen place
    And a window names the version, says it was downloaded and checked, to quit Wharf before installing it, and how
    And "Show in folder" opens the folder it was saved in
    And Wharf never runs or installs what it downloaded
    # The released files carry no version, so that a link to the newest one
    # keeps working (dev/releasing.md §5); the saved one says what it is.
    # The suffixes are the release workflow's (dev/releasing.md §3); renaming
    # one there without here leaves that system with no download.

  Scenario: A download that does not match is not kept
    Given the check found a newer release with a file for this system
    When the downloaded file does not match the release's SHA256SUMS
    Then nothing is left at the chosen place, and no partial file beside it
    And a notice says the download did not match and was not saved

  Scenario: A release without a checked file for this system offers its page
    Given the newest release has no file for this system, or no SHA256SUMS,
      or names an address for one that is not an HTTPS address of GitHub's
    When the check finds that release
    Then "Open release page" is offered instead of "Download…"
    And nothing is downloaded that could not be checked

  Scenario: Webserver status while nothing is running
    Given no project is running
    When the user opens Settings
    Then the active webserver is described as starting with the first project, not as "stopped"
    And each webserver shows its name and version, not where it was installed from
    And the projects a webserver serves are named when the pointer rests on it, not in the list

  Scenario: A webserver that is not installed says where it belongs
    Given the "apache" binary is not in "bin/apache/"
    When the user opens Settings
    Then "apache" is marked as not installed
    And the GUI shows where its binary is expected and can open that folder

  Scenario: Choosing light or dark appearance
    Given the appearance follows the system
    When the user selects "Dark" under "Appearance"
    Then the window switches to the dark theme at once
    And "appearance": "dark" is written to config/wharf.json
    And choosing "System" again removes the key, so the window follows the OS

  Scenario: Choosing the browser projects open in
    Given projects open in the system's default browser
    When the user picks Firefox for "Open projects in" under "Browser" in General
    Then "browser" is written to config/wharf.json with Firefox's location
    And "Open" in the window, in a project's settings and in the tray opens the project in Firefox
    And picking "Default browser" removes the key again

  # INFO: The OS decides what a browser is. A tool that registers as one, such
  # as Hammerspoon on macOS, is listed too; Wharf keeps no names of its own.
  Scenario: The browser list comes from the operating system
    Given Firefox and Google Chrome are installed
    When the user opens General
    Then "Open projects in" offers "Default browser", Firefox, Google Chrome and "Other…"
    And a browser installed later is offered the next time General is opened
    And apps the operating system does not know as browsers are not offered
    And "Other…" opens a file picker for a browser that is not listed

  Scenario: A chosen browser that is gone falls back to the default
    Given "browser" names a browser that is no longer there
    When the user opens a project
    Then it opens in the system's default browser
    And General says the chosen browser was not found, and where it was expected

  Scenario: Resetting Wharf
    Given projects exist in "www/" and one was added from elsewhere
    When the user chooses "Reset Wharf…" in Settings and confirms
    Then every service is stopped
    And every project is unregistered, and its folder is left where it is
    And everything in "config/" is deleted: settings, custom webserver configs and PHP settings
    And project certificates, generated configs and service logs are deleted
    And wharf.json is back to what a first start writes
    And downloaded PHP versions and webservers are kept
    And no elevation prompt is shown

  Scenario: Resetting Wharf and deleting the projects in www/
    Given projects exist in "www/" and one was added from elsewhere
    When the user chooses "Reset Wharf…", ticks "Also delete the projects in www/" and confirms
    Then every folder in "www/" is deleted
    And a folder added from elsewhere is still left where it is

  Scenario: Reset asks first
    When the user chooses "Reset Wharf…" in Settings
    Then a warning says in plain words what is deleted and what is kept
    And the folders in "www/" are kept unless the user ticks "Also delete the projects in www/"
    And once ticked, the warning names every folder that will be deleted
    And nothing is deleted unless the user confirms
