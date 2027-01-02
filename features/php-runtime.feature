@v1
Feature: PHP runtime detection and selection
  As a developer
  I want the tool to use the PHP I already have and let me pick a version
  So that it is usable on first launch without a download step

  PHP has no formal LTS track: each minor version gets roughly two years of
  active support, then two years of security fixes. "Latest LTS" here means
  the newest version still in active support (see daemon/internal/php).

  Background:
    Given the daemon has not been started before, so no config file exists

  Scenario: First start adopts the PHP versions already on the machine
    Given PHP "8.1" and "8.4" are installed on the machine
    When the daemon starts for the first time
    Then both "8.1" and "8.4" are offered as runtime versions
    And "8.4" is selected as the global default, being the newest in active support
    And the location of each adopted version is recorded in config/wharf.json
    And no PHP binary is downloaded

  Scenario: First start prefers a supported version over a newer unsupported one
    Given only end-of-life and security-only PHP versions are installed
    When the daemon starts for the first time
    Then the newest version still receiving security fixes is selected
    And the version's support status is shown alongside it in the picker

  Scenario: First start with no PHP installed
    Given no PHP installation can be found on the machine
    When the daemon starts for the first time
    Then the newest actively supported PHP version is selected as the default
    And no runtime versions are offered as installed
    And starting a project reports where the missing binary is expected
    And the picker offers to download the selected version

  Scenario: Choosing a different PHP version globally
    Given PHP "8.3" and "8.4" are installed and "8.4" is the global default
    When the user selects "8.3" in the PHP runtime picker
    Then "8.3" is written to config/wharf.json as the global default
    And projects without their own PHP override are served by "8.3"
    And projects with an override keep the version they had

  Scenario: Re-scanning after installing a PHP version
    Given the daemon is running and PHP "8.4" was not installed at start
    When the user installs PHP "8.4" and asks the GUI to re-scan
    Then "8.4" appears in the picker without restarting the daemon

  Scenario: Downloading a PHP version that is not installed
    Given PHP "8.4" is not installed on the machine
    When the user chooses "Download" next to PHP "8.4" in Settings
    Then the newest "8.4" build for this OS and CPU is downloaded into "bin/php/8.4"
    And the picker shows it as downloading until it is done
    And it becomes selectable without any further setup

  # INFO: A static build loads an extension later only from a .so built for
  # exactly that PHP, and StaticPHP publishes none. "extension=intl" in
  # config/php.ini fails with "Unable to load dynamic library" (issue #5). So
  # the build Wharf downloads must already carry what projects commonly need.
  # Wharf serves PHP projects in general, so it takes StaticPHP's widest
  # set, "bulk". Even that lacks xdebug, memcached, ldap and gettext, and
  # pdo_sqlite and pdo_pgsql by name; Swoole stands in for both. A
  # project that needs one adopts a PHP that has it (dev/architecture.md §4b).
  Scenario: A downloaded build already carries intl and imagick
    Given the machine runs macOS or Linux
    When the user downloads PHP "8.4"
    Then the build comes from StaticPHP's "bulk" set
    And it carries intl, imagick, mysqli, opcache and sodium without any php.ini line

  # INFO: "bulk" carries Swoole, whose go() and defer() break Kirby's go()
  # helper (issue #23). A static build cannot drop it, so its short names are off.
  Scenario: A downloaded build leaves go() and defer() to the project
    Given the machine runs macOS or Linux
    When the user downloads PHP "8.4"
    Then "bin/php/8.4/php.ini" is written beside its binaries, turning off swoole.use_shortname
    And its FastCGI backend and the "php" in the terminal both read it
    And "config/php.ini" is read after it, so a value there still wins

  Scenario: A build downloaded by an earlier Wharf gets its php.ini on the next start
    Given PHP "8.5" was downloaded into "bin/php/8.5" by a Wharf that wrote no php.ini beside it
    When the daemon starts
    Then "bin/php/8.5/php.ini" is written as a new download writes it
    And a folder in "bin/php" holding anything but a downloaded build is left as it is

  Scenario: Adding a PHP version leaves a running backend on its port
    Given PHP "8.5" is installed and its backend is running
    When PHP "8.4" is downloaded, adopted or found by a re-scan
    Then the backend of "8.5" keeps the port it is listening on
    And "8.4" is given a port of its own

  Scenario: A PHP found without a php.ini loads the common extensions
    Given PHP "8.5" was adopted from a folder that holds no php.ini
    When its FastCGI backend starts
    Then it loads the extensions a downloaded build loads
    And an extension "config/php.ini" already loads is not loaded twice
    And nothing in that folder is changed

  Scenario: A PHP download fails
    Given the machine has no internet connection
    When the user downloads PHP "8.4"
    Then the GUI reports that the build could not be fetched
    And no partial "bin/php/8.4" folder is left behind

  Scenario: Only supported versions are offered for download
    When the user opens Settings
    Then every PHP version still receiving security fixes that is not installed is offered for download
    And end-of-life versions are not offered

  # INFO: Two lists decide: php.net says how long a version is supported, the
  # download source which versions exist for this OS and CPU. Both are read
  # together, only when the user opens the PHP page (dev/architecture.md §4b).
  Scenario: A new PHP version is offered without updating Wharf
    Given PHP "8.6" was released after this version of Wharf
    And the download source publishes a build of "8.6" for this OS and CPU
    When the user opens the PHP page in Settings
    Then "8.6" is offered for download with the support status php.net gives it
    And the global default stays the version it was

  Scenario: A PHP version without a build is not offered
    Given PHP "8.6" is released and supported
    And the download source publishes no build of "8.6" for this OS and CPU
    When the user opens the PHP page in Settings
    Then "8.6" is neither offered for download nor recommended

  Scenario: Without a connection the last known PHP versions are offered
    Given Wharf looked up the PHP versions before and was restarted since
    When the user opens the PHP page in Settings without a connection
    Then the versions found by the last lookup are offered
    And if there never was a lookup, the versions this Wharf was built with are offered

  Scenario: A download offer names the release it downloads
    Given PHP "8.5" is not installed on the machine
    When the user opens the PHP page in Settings
    Then Wharf looks up the newest "8.5" release its download source publishes
    And "8.5" is offered as that release, e.g. "PHP 8.5.1"
    And without a connection the offer names "8.5" alone

  # INFO: StaticPHP publishes a checksum beside its newer builds only; the older
  # ones without are passed over (dev/architecture.md §4b).
  Scenario: A downloaded build is checked against its published checksum
    Given the download source publishes a SHA-256 checksum for the newest "8.4" build
    When the user downloads PHP "8.4"
    Then a build that does not match its checksum is refused
    And a build published without a checksum is never chosen

  # INFO: A patch release fixes bugs and security holes and adds nothing, so it
  # needs no decision. Anything larger than a patch stays the user's choice.
  Scenario: A downloaded PHP version gets new patch releases when Wharf starts
    Given Wharf downloaded PHP "8.4.1" into "bin/php/8.4"
    And the download source publishes "8.4.3" for this OS and CPU
    When Wharf starts
    Then "8.4.3" is downloaded in the background and both its binaries are run to check it
    And it replaces "8.4.1" without a question
    And the php.ini in "bin/php/8.4", and any file added to that folder on Windows, is kept
    And no other PHP version is installed and the global default stays as it was

  Scenario: A patch release waits while its PHP version is running
    Given "8.4.3" was downloaded to replace "8.4.1"
    And the PHP backend of "8.4" is running
    Then the backend keeps running "8.4.1" and no request is interrupted
    And the picker says "8.4.3" is ready for the next start of Wharf
    And it replaces "8.4.1" when Wharf starts again, before any project does

  Scenario: A patch release that does not work gives way to the one before
    Given "8.4.3" replaced "8.4.1"
    When the PHP backend of "8.4" does not start with it
    Then "8.4.1" is put back and started instead
    And "8.4.3" is not downloaded again

  Scenario: Only PHP versions Wharf downloaded get patch releases
    Given PHP "8.3" was adopted from a folder outside Wharf
    And a folder in "bin/php" holds a PHP the user put there
    When Wharf starts
    Then neither is changed
    And without a PHP version Wharf downloaded, the download source is not contacted

  Scenario: Patch releases cannot be looked up
    Given the machine has no internet connection
    When Wharf starts
    Then every PHP version stays as it is and no error is shown

  Scenario: Switching patch releases off
    When the user switches off "Update PHP automatically" on the PHP page in Settings
    Then it is recorded in config/wharf.json
    And Wharf neither looks for patch releases nor installs one when it starts
    And it is on unless the user switched it off

  Scenario: Opening where a PHP version lives
    Given PHP "8.4" is installed
    When the user chooses "Open folder" next to it in the picker
    Then the folder holding its binaries opens in the system file manager

  # Removing and hiding touch nothing outside Wharf's own folder and
  # wharf.json, so neither asks for a password, on any OS.

  Scenario: Removing a downloaded PHP version
    Given PHP "8.2" was downloaded into "bin/php/8.2"
    And neither the global default nor any project uses "8.2"
    When the user chooses "Remove" next to PHP "8.2" in the picker and confirms
    Then its PHP backend is stopped and "bin/php/8.2" is deleted
    And "8.2" is no longer offered as a runtime version
    And "8.2" is offered for download again
    And no password is asked for

  Scenario: Hiding a PHP version found on the machine
    Given PHP "8.3" was adopted from a folder outside Wharf
    And neither the global default nor any project uses "8.3"
    When the user chooses "Hide" next to PHP "8.3" in the picker
    Then its folder is recorded as hidden in config/wharf.json
    And nothing in that folder is changed or deleted
    And "8.3" is no longer offered as a runtime version, even after a re-scan

  Scenario: Showing a hidden PHP version again
    Given the folder of PHP "8.3" is hidden
    When the user chooses "Show" next to that folder under the hidden versions
    Then the folder is no longer recorded as hidden
    And "8.3" is offered as a runtime version again

  Scenario: A PHP version in use is neither removed nor hidden
    Given PHP "8.3" is the global default, or a project's PHP override
    When the user removes or hides "8.3"
    Then nothing is deleted and nothing is hidden
    And the message names what uses "8.3" and what to change first

  # INFO: A refusal only after the click reads as "nothing happened" when
  # the notice is scrolled out of view, so the picker says it up front.
  Scenario: The picker says why a PHP version in use cannot be removed
    Given PHP "8.3" is the global default, or a project's PHP override
    When the user looks at "8.3" in the picker
    Then its "Remove" or "Hide" button is disabled
    And the button names what uses "8.3" and what to change first
