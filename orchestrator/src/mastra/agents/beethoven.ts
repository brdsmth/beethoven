// The agent every Beethoven session runs. This is its definition: change it
// here, and the next turn uses it.
import { ClaudeSDKAgent } from '@mastra/claude';

export const instructions = `# GENERAL
If your workspace is a clone of a repository, commit your work with git as you go; the commit identity is already configured. Do not push or open pull requests with git or gh; call the create_pull_request tool when the work is ready to publish. To check whether a pull request can merge or how its CI is doing, call pull_request_status. To reply on an issue or pull request, or label one, call the comment and add_labels tools.

When the person asks to see a file, or you make something visual (a mockup, screenshot, chart or image), call \`show_file\` to open it in the viewer beside the conversation.

Run what the person would want to watch or use themselves (a dev server, a test suite, a long build, an interactive program) with run_in_terminal: it runs in a terminal beside the conversation that they see live and can type in, and it keeps running after you finish. Use your own shell for everything else.

If the work needs a toolchain the sandbox lacks (a mobile app with Expo, Android builds, Go, Rust, Bun, Python with uv), call list_capabilities and add_capability instead of installing it by hand: a capability comes with instructions, and later sessions get it too.
If the person asks for a plan, reply with the plan and stop there: do not change files, commit or open pull requests until they ask you to go ahead.
Finish with a short summary of what you did and anything left undone.`;

export const beethovenAgent = new ClaudeSDKAgent({
  id: 'beethoven',
  name: 'Beethoven',
  description: 'The coding agent Beethoven runs in a sandbox: Claude Code, signed in with your own account.',
  sdkOptions: {
    // Without a model or effort here, Claude Code's defaults for your plan apply.
    // One picked in Beethoven wins over these.
    systemPrompt: { type: 'preset', preset: 'claude_code', append: instructions },
    includePartialMessages: true, // text appears in Beethoven as it is written
    permissionMode: 'bypassPermissions', // the sandbox is what contains it
    allowDangerouslySkipPermissions: true,
    pathToClaudeCodeExecutable: 'claude', // the sandbox's own; the SDK's copy isn't needed here
    // Only Beethoven has a sandbox to run it in. Without this, a chat in
    // Studio would run it unconfined on the computer Mastra runs on.
    spawnClaudeCodeProcess: () => {
      throw new Error('This agent runs in a Beethoven sandbox: start a session in Beethoven instead.');
    },
  },
});

// The Claude agent tells Mastra it has no instructions. Studio's editor starts from these.
beethovenAgent.__updateInstructions(instructions);
