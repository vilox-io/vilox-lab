import cryptoFramework from '@ohos.security.cryptoFramework';
import util from '@ohos.util';
import { KeyboardAvoidMode } from '@ohos.arkui.UIContext';
import { labGet, labPost, NetResult } from './LabNet';

interface SceneMenuConfig {
  id: string;
  title: string;
}

interface SceneFieldConfig {
  label: string;
  isProtected: boolean;
}

interface SceneStepConfig {
  heading: string;
  order: string[];
  primary: SceneFieldConfig;
  aux: SceneFieldConfig;
  submitLabel: string;
}

interface SceneIDs {
  loading: string;
  root: string;
  heading: string;
  primary: string;
  aux: string;
  submit: string;
  message: string;
  primary2: string;
  aux2: string;
  done: string;
  echo: string;
  token: string;
}

interface SceneMessages {
  missing: string;
  short: string;
  unavailable: string;
}

interface SceneConfig {
  run: string;
  suffix: string;
  variant: number;
  menu: SceneMenuConfig;
  title: string;
  salt: string;
  minLength: number;
  ids: SceneIDs;
  steps: SceneStepConfig[];
  messages: SceneMessages;
}

interface SceneSubmitReply {
  ok?: boolean;
  message?: string;
  account?: string;
  welcomeToken?: string;
  error?: string;
}

function emptySceneConfig(): SceneConfig {
  const publicField: SceneFieldConfig = { label: '', isProtected: false };
  const protectedField: SceneFieldConfig = { label: '', isProtected: true };
  return {
    run: '',
    suffix: '',
    variant: 0,
    menu: { id: '', title: '' },
    title: '',
    salt: '',
    minLength: 0,
    ids: {
      loading: '', root: '', heading: '', primary: '', aux: '', submit: '', message: '',
      primary2: '', aux2: '', done: '', echo: '', token: '',
    },
    steps: [
      { heading: '', order: ['primary', 'aux'], primary: publicField, aux: publicField, submitLabel: '' },
      { heading: '', order: ['primary', 'aux'], primary: protectedField, aux: protectedField, submitLabel: '' },
    ],
    messages: { missing: '', short: '', unavailable: '' },
  };
}

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes).map((byte: number): string => byte.toString(16).padStart(2, '0')).join('');
}

export function sceneSuffix(run: string): string {
  const hash = cryptoFramework.createMd('SHA256');
  hash.updateSync({ data: new util.TextEncoder().encodeInto('vilox-lab-scene:' + run) });
  return toHex(hash.digestSync().data).substring(0, 12);
}

export function sceneMenuId(suffix: string): string {
  return 'lab-nav-q-' + suffix;
}

export function sceneMenuTitle(suffix: string): string {
  return 'Scene ' + suffix.substring(0, 6);
}

function sceneDigest(salt: string, value: string): string {
  const hash = cryptoFramework.createMd('SHA256');
  hash.updateSync({ data: new util.TextEncoder().encodeInto(salt + ':' + value) });
  return toHex(hash.digestSync().data);
}

@Component
export struct UnseenScreen {
  @State loaded: boolean = false;
  @State loadFailed: boolean = false;
  @State step: number = 0;
  @State primary1: string = '';
  @State aux1: string = '';
  @State primary2: string = '';
  @State aux2: string = '';
  @State message: string = '';
  @State busy: boolean = false;
  @State completedMessage: string = '';
  @State completedAccount: string = '';
  @State welcomeToken: string = '';
  private localSuffix: string = sceneSuffix(AppStorage.get<string>('labRun') ?? '');
  private config: SceneConfig = emptySceneConfig();
  private previousKeyboardAvoidMode?: KeyboardAvoidMode;

  aboutToAppear(): void {
    const ui = this.getUIContext();
    this.previousKeyboardAvoidMode = ui.getKeyboardAvoidMode();
    ui.setKeyboardAvoidMode(KeyboardAvoidMode.RESIZE);
    this.loadConfig();
  }

  aboutToDisappear(): void {
    if (this.previousKeyboardAvoidMode !== undefined) {
      this.getUIContext().setKeyboardAvoidMode(this.previousKeyboardAvoidMode);
    }
  }

  async loadConfig(): Promise<void> {
    this.loadFailed = false;
    try {
      const res: NetResult = await labGet('/api/scene/config');
      if (res.code !== 200) {
        this.loadFailed = true;
        return;
      }
      const parsed = JSON.parse(res.body) as SceneConfig;
      if (parsed.steps.length < 2) {
        this.loadFailed = true;
        return;
      }
      this.config = parsed;
      this.loaded = true;
    } catch (e) {
      this.loadFailed = true;
    }
  }

  advance(): void {
    if (!this.loaded || this.busy) {
      return;
    }
    this.message = '';
    if (this.primary1.length === 0 || this.aux1.length === 0) {
      this.message = this.config.messages.missing;
      return;
    }
    this.aux1 = '';
    this.primary2 = '';
    this.aux2 = '';
    this.step = 1;
  }

  async submit(): Promise<void> {
    if (!this.loaded || this.busy) {
      return;
    }
    this.message = '';
    if (this.primary2.length === 0) {
      this.message = this.config.messages.missing;
      return;
    }
    if (this.primary2.length < this.config.minLength) {
      this.message = this.config.messages.short;
      return;
    }
    const cfg = this.config;
    let digest = '';
    try {
      digest = sceneDigest(cfg.salt, this.primary2);
    } catch (e) {
      this.message = cfg.messages.unavailable;
      return;
    }
    const reference = this.primary1;
    this.primary2 = '';
    this.aux2 = '';
    this.busy = true;
    try {
      const payload: Record<string, string> = { 'page': cfg.suffix, 'ref': reference, 'digest': digest };
      const res: NetResult = await labPost('/api/scene/submit', JSON.stringify(payload));
      let reply: SceneSubmitReply | undefined = undefined;
      if (res.body.length > 0) {
        try {
          reply = JSON.parse(res.body) as SceneSubmitReply;
        } catch (e) {
          reply = undefined;
        }
      }
      if (res.code === 200) {
        if (reply !== undefined && reply.ok === true &&
          reply.welcomeToken !== undefined && reply.welcomeToken.length > 0 &&
          reply.account !== undefined && reply.account.length > 0 &&
          reply.message !== undefined && reply.message.length > 0) {
          this.completedMessage = reply.message;
          this.completedAccount = reply.account;
          this.welcomeToken = reply.welcomeToken;
          this.message = '';
        } else {
          this.message = cfg.messages.unavailable;
        }
      } else if (res.code === 401 || res.code === 409) {
        const serverMessage = reply?.message ?? '';
        this.message = serverMessage.length > 0 ? serverMessage : cfg.messages.unavailable;
      } else {
        this.message = cfg.messages.unavailable;
      }
    } catch (e) {
      this.message = cfg.messages.unavailable;
    } finally {
      this.busy = false;
    }
  }

  build() {
    Scroll() {
      Column({ space: 8 }) {
        if (!this.loaded) {
          if (this.loadFailed) {
            Text('Unavailable ' + this.localSuffix.substring(0, 6)).fontColor(Color.Red)
              .id('q-' + this.localSuffix + '-5')
          } else {
            LoadingProgress().width(48).height(48).id('q-' + this.localSuffix + '-w')
          }
        } else if (this.completedMessage.length > 0) {
          Text(this.completedMessage).fontSize(18).fontWeight(FontWeight.Medium).id(this.config.ids.done)
          Text(this.completedAccount).id(this.config.ids.echo)
          Text(this.welcomeToken).id(this.config.ids.token)
        } else if (this.step === 0) {
          Text(this.config.steps[0].heading).fontSize(18).fontWeight(FontWeight.Medium)
            .id(this.config.ids.heading)
          if (this.config.steps[0].order[0] === 'primary') {
            TextInput({ placeholder: this.config.steps[0].primary.label, text: this.primary1 })
              .id(this.config.ids.primary).onChange((v: string) => { this.primary1 = v; })
            TextInput({ placeholder: this.config.steps[0].aux.label, text: this.aux1 })
              .id(this.config.ids.aux).onChange((v: string) => { this.aux1 = v; })
          } else {
            TextInput({ placeholder: this.config.steps[0].aux.label, text: this.aux1 })
              .id(this.config.ids.aux).onChange((v: string) => { this.aux1 = v; })
            TextInput({ placeholder: this.config.steps[0].primary.label, text: this.primary1 })
              .id(this.config.ids.primary).onChange((v: string) => { this.primary1 = v; })
          }
          Button(this.config.steps[0].submitLabel).id(this.config.ids.submit)
            .onClick(() => { this.advance(); })
          if (this.message.length > 0) {
            Text(this.message).fontColor(Color.Red).id(this.config.ids.message)
          }
        } else {
          Text(this.config.steps[1].heading).fontSize(18).fontWeight(FontWeight.Medium)
            .id(this.config.ids.heading)
          if (this.config.steps[1].order[0] === 'primary') {
            TextInput({ placeholder: this.config.steps[1].primary.label, text: this.primary2 })
              .type(InputType.Password).id(this.config.ids.primary2)
              .onChange((v: string) => { this.primary2 = v; })
            TextInput({ placeholder: this.config.steps[1].aux.label, text: this.aux2 })
              .type(InputType.Password).id(this.config.ids.aux2)
              .onChange((v: string) => { this.aux2 = v; })
          } else {
            TextInput({ placeholder: this.config.steps[1].aux.label, text: this.aux2 })
              .type(InputType.Password).id(this.config.ids.aux2)
              .onChange((v: string) => { this.aux2 = v; })
            TextInput({ placeholder: this.config.steps[1].primary.label, text: this.primary2 })
              .type(InputType.Password).id(this.config.ids.primary2)
              .onChange((v: string) => { this.primary2 = v; })
          }
          Button(this.config.steps[1].submitLabel).id(this.config.ids.submit).enabled(!this.busy)
            .onClick(() => { this.submit(); })
          if (this.message.length > 0) {
            Text(this.message).fontColor(Color.Red).id(this.config.ids.message)
          }
        }
      }.padding(16).width('100%').alignItems(HorizontalAlign.Start)
    }.height('100%').id(this.loaded ? this.config.ids.root : 'q-' + this.localSuffix + '-0')
  }
}
