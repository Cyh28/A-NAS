"""What scripts/contract-lists.sh says of a change to the contract's lists.

The lists name what the contract's checks let pass for now, and only get
shorter. The tests of internal/httpapi fail when a list and a run differ, in
both directions, so they cannot tell a line that was added to make them pass
from one that belongs there: this script can, by the change's base. Each case
here commits a change on top of a base commit and runs the script there.
"""

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("contract-lists.sh")
GIT = shutil.which("git")
BASH = shutil.which("bash")

UNCHECKED = "internal/httpapi/testdata/unchecked-operations.txt"
FINDINGS = "internal/httpapi/testdata/contract-findings.txt"
BASE = {
    UNCHECKED: "# Operations without a checked success.\nGET /api/v1/a\nPOST /api/v1/b\n\nDELETE /api/v1/c/{id}\n",
    FINDINGS: "# Answers that leave the contract.\nGET /api/v1/a 404 undeclared status\n",
    "README.md": "base\n",
}

# name: (the files of the change, None for a removed one; whether it passes)
CHANGES = {
    "nothing of the lists": ({"README.md": "changed\n"}, True),
    "a line taken off": ({UNCHECKED: "# Operations without a checked success.\nGET /api/v1/a\nDELETE /api/v1/c/{id}\n"}, True),
    "every line taken off": ({UNCHECKED: "# Operations without a checked success.\n", FINDINGS: ""}, True),
    "the comment rewritten and the lines sorted anew": (
        {UNCHECKED: "# Another comment.\n# Of two lines.\n\nPOST /api/v1/b\nGET /api/v1/a\nDELETE /api/v1/c/{id}\n"},
        True,
    ),
    "a list removed": ({FINDINGS: None}, True),
    "a line added": ({UNCHECKED: BASE[UNCHECKED] + "GET /api/v1/new\n"}, False),
    "a line added to the other list": ({FINDINGS: BASE[FINDINGS] + "GET /api/v1/a 500 undeclared status\n"}, False),
    # An operation that moves without a checked success would have to be
    # listed under its new path: it gets its check instead.
    "one line taken off and another added": (
        {UNCHECKED: "# Operations without a checked success.\nGET /api/v1/a\nPOST /api/v1/b\nDELETE /api/v1/moved/{id}\n"},
        False,
    ),
    "a line added and commented": ({UNCHECKED: BASE[UNCHECKED] + "# For now.\nPUT /api/v1/d\n"}, False),
}


def git(directory, *arguments):
    environment = dict(os.environ, GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_SYSTEM=os.devnull)
    subprocess.run(
        [GIT, "-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", *arguments],
        cwd=directory, check=True, capture_output=True, env=environment,
    )


def write(directory, files):
    for name, content in files.items():
        path = Path(directory, name)
        if content is None:
            path.unlink()
            continue
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content, encoding="utf-8", newline="\n")


@unittest.skipUnless(GIT and BASH, "needs git and bash")
class ContractListsTest(unittest.TestCase):
    def setUp(self):
        holder = tempfile.TemporaryDirectory()
        self.addCleanup(holder.cleanup)
        self.directory = holder.name
        git(self.directory, "init", "--quiet", "--initial-branch=main")
        write(self.directory, BASE)
        git(self.directory, "add", "--all")
        git(self.directory, "commit", "--quiet", "--message=base")

    def change(self, files):
        write(self.directory, files)
        git(self.directory, "add", "--all")
        git(self.directory, "commit", "--quiet", "--allow-empty", "--message=change")

    def run_script(self, event=None, directory=None):
        environment = {name: value for name, value in os.environ.items() if name != "GITHUB_EVENT_NAME"}
        if event:
            environment["GITHUB_EVENT_NAME"] = event
        return subprocess.run(
            [BASH, str(SCRIPT)], cwd=directory or self.directory, capture_output=True, text=True, env=environment,
        )

    def test_a_pull_request_is_compared_with_its_merge_commits_parent(self):
        for name, (files, passes) in CHANGES.items():
            with self.subTest(name):
                self.setUp()
                self.change(files)
                result = self.run_script("pull_request")
                self.assertEqual(result.returncode == 0, passes, result.stdout + result.stderr)
                if not passes:
                    self.assertIn("only gets shorter", result.stderr)

    def test_a_branch_is_compared_with_where_it_left_origin_main(self):
        git(self.directory, "update-ref", "refs/remotes/origin/main", "HEAD")
        self.change({"README.md": "a commit of the branch\n"})
        self.change({UNCHECKED: BASE[UNCHECKED] + "GET /api/v1/new\n"})
        self.change({"README.md": "a later commit of the branch\n"})
        result = self.run_script()
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("GET /api/v1/new", result.stderr)
        self.assertNotIn("GET /api/v1/a", result.stderr)

    def test_a_list_the_base_does_not_have_is_new_as_a_whole(self):
        git(self.directory, "rm", "--quiet", FINDINGS)
        git(self.directory, "commit", "--quiet", "--message=base without one list")
        self.change({FINDINGS: "GET /api/v1/a 404 undeclared status\nGET /api/v1/b 404 undeclared status\n"})
        result = self.run_script("pull_request")
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_without_history_it_says_so_and_passes(self):
        # No origin/main to have left.
        self.change({UNCHECKED: BASE[UNCHECKED] + "GET /api/v1/new\n"})
        result = self.run_script()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("not compared", result.stdout)
        # No repository at all: a copy of the files.
        with tempfile.TemporaryDirectory() as copy:
            write(copy, BASE)
            result = self.run_script(directory=copy)
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn("not compared", result.stdout)

    def test_a_pull_request_without_its_parent_fails(self):
        # The base commit alone, as a checkout of depth 1 leaves a merge commit.
        result = self.run_script("pull_request")
        self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertIn("fetch-depth", result.stderr)


if __name__ == "__main__":
    unittest.main()
