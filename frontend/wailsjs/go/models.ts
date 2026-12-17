export namespace clip {
	
	export class Caps {
	    platform: string;
	    readFiles: boolean;
	    writeFiles: boolean;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new Caps(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platform = source["platform"];
	        this.readFiles = source["readFiles"];
	        this.writeFiles = source["writeFiles"];
	        this.note = source["note"];
	    }
	}

}

export namespace main {
	
	export class NearbyView {
	    id: string;
	    name: string;
	    addrs: string[];
	
	    static createFrom(source: any = {}) {
	        return new NearbyView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.addrs = source["addrs"];
	    }
	}
	export class PeerView {
	    id: string;
	    name: string;
	    fingerprint: string;
	    addrs: string[];
	    nearby: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PeerView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.fingerprint = source["fingerprint"];
	        this.addrs = source["addrs"];
	        this.nearby = source["nearby"];
	    }
	}
	export class SelfView {
	    id: string;
	    name: string;
	    fingerprint: string;
	    port: number;
	    version: string;
	
	    static createFrom(source: any = {}) {
	        return new SelfView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.fingerprint = source["fingerprint"];
	        this.port = source["port"];
	        this.version = source["version"];
	    }
	}
	export class State {
	    self: SelfView;
	    settings: store.Settings;
	    peers: PeerView[];
	    nearby: NearbyView[];
	    items: store.Item[];
	    pairing: node.PairingView;
	    clipboard: clip.Caps;
	    listenError: string;
	    dataDir: string;
	
	    static createFrom(source: any = {}) {
	        return new State(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.self = this.convertValues(source["self"], SelfView);
	        this.settings = this.convertValues(source["settings"], store.Settings);
	        this.peers = this.convertValues(source["peers"], PeerView);
	        this.nearby = this.convertValues(source["nearby"], NearbyView);
	        this.items = this.convertValues(source["items"], store.Item);
	        this.pairing = this.convertValues(source["pairing"], node.PairingView);
	        this.clipboard = this.convertValues(source["clipboard"], clip.Caps);
	        this.listenError = source["listenError"];
	        this.dataDir = source["dataDir"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace node {
	
	export class IncomingView {
	    sessionId: string;
	    name: string;
	    fingerprint: string;
	    addr: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new IncomingView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	        this.fingerprint = source["fingerprint"];
	        this.addr = source["addr"];
	        this.status = source["status"];
	    }
	}
	export class OutPair {
	    sessionId: string;
	    addr: string;
	    peerId: string;
	    peerName: string;
	    fingerprint: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new OutPair(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.addr = source["addr"];
	        this.peerId = source["peerId"];
	        this.peerName = source["peerName"];
	        this.fingerprint = source["fingerprint"];
	        this.status = source["status"];
	    }
	}
	export class PairingView {
	    windowOpen: boolean;
	    // Go type: time
	    expiresAt: any;
	    attemptsLeft: number;
	    incoming: IncomingView[];
	
	    static createFrom(source: any = {}) {
	        return new PairingView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowOpen = source["windowOpen"];
	        this.expiresAt = this.convertValues(source["expiresAt"], null);
	        this.attemptsLeft = source["attemptsLeft"];
	        this.incoming = this.convertValues(source["incoming"], IncomingView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace store {
	
	export class Item {
	    id: string;
	    peerId: string;
	    peerName: string;
	    dir: string;
	    kind: string;
	    text?: string;
	    name?: string;
	    size?: number;
	    sha256?: string;
	    path?: string;
	    status: string;
	    error?: string;
	    // Go type: time
	    time: any;
	    unread?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Item(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.peerId = source["peerId"];
	        this.peerName = source["peerName"];
	        this.dir = source["dir"];
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.name = source["name"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	        this.path = source["path"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.time = this.convertValues(source["time"], null);
	        this.unread = source["unread"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Settings {
	    name: string;
	    port: number;
	    receiveDir: string;
	    fontScale?: number;
	    winWidth?: number;
	    winHeight?: number;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.port = source["port"];
	        this.receiveDir = source["receiveDir"];
	        this.fontScale = source["fontScale"];
	        this.winWidth = source["winWidth"];
	        this.winHeight = source["winHeight"];
	    }
	}

}

