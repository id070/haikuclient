export namespace main {
	
	export class AccountDTO {
	    ID: number;
	    Email: string;
	    Initials: string;
	    Color: string;
	    Unread: number;
	    ErrShort: string;
	    ErrFull: string;
	    Paused: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AccountDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Email = source["Email"];
	        this.Initials = source["Initials"];
	        this.Color = source["Color"];
	        this.Unread = source["Unread"];
	        this.ErrShort = source["ErrShort"];
	        this.ErrFull = source["ErrFull"];
	        this.Paused = source["Paused"];
	    }
	}
	export class AttachmentDTO {
	    Index: number;
	    Filename: string;
	    Size: number;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Index = source["Index"];
	        this.Filename = source["Filename"];
	        this.Size = source["Size"];
	    }
	}
	export class CheckRow {
	    Line: number;
	    Email: string;
	    Status: string;
	    Server: string;
	    Message: string;
	    Count: number;
	    Token: string;
	
	    static createFrom(source: any = {}) {
	        return new CheckRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Line = source["Line"];
	        this.Email = source["Email"];
	        this.Status = source["Status"];
	        this.Server = source["Server"];
	        this.Message = source["Message"];
	        this.Count = source["Count"];
	        this.Token = source["Token"];
	    }
	}
	export class ManualServer {
	    Host: string;
	    Port: number;
	    Security: string;
	    Username: string;
	
	    static createFrom(source: any = {}) {
	        return new ManualServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Host = source["Host"];
	        this.Port = source["Port"];
	        this.Security = source["Security"];
	        this.Username = source["Username"];
	    }
	}
	export class MessageDTO {
	    ID: number;
	    AccountID: number;
	    AccountEmail: string;
	    Initials: string;
	    Color: string;
	    FromName: string;
	    FromAddr: string;
	    Subject: string;
	    Date: string;
	    Read: boolean;
	    Junk: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MessageDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.AccountID = source["AccountID"];
	        this.AccountEmail = source["AccountEmail"];
	        this.Initials = source["Initials"];
	        this.Color = source["Color"];
	        this.FromName = source["FromName"];
	        this.FromAddr = source["FromAddr"];
	        this.Subject = source["Subject"];
	        this.Date = source["Date"];
	        this.Read = source["Read"];
	        this.Junk = source["Junk"];
	    }
	}
	export class MessageView {
	    ID: number;
	    Subject: string;
	    FromName: string;
	    FromAddr: string;
	    To: string;
	    Date: string;
	    AccountEmail: string;
	    Doc: string;
	    HasRemoteImages: boolean;
	    ImagesShown: boolean;
	    Attachments: AttachmentDTO[];
	
	    static createFrom(source: any = {}) {
	        return new MessageView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Subject = source["Subject"];
	        this.FromName = source["FromName"];
	        this.FromAddr = source["FromAddr"];
	        this.To = source["To"];
	        this.Date = source["Date"];
	        this.AccountEmail = source["AccountEmail"];
	        this.Doc = source["Doc"];
	        this.HasRemoteImages = source["HasRemoteImages"];
	        this.ImagesShown = source["ImagesShown"];
	        this.Attachments = this.convertValues(source["Attachments"], AttachmentDTO);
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
	export class ProxySettings {
	    Type: string;
	    Host: string;
	    Port: number;
	    Username: string;
	    Password: string;
	    HasPassword: boolean;
	    Broken: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProxySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Type = source["Type"];
	        this.Host = source["Host"];
	        this.Port = source["Port"];
	        this.Username = source["Username"];
	        this.Password = source["Password"];
	        this.HasPassword = source["HasPassword"];
	        this.Broken = source["Broken"];
	    }
	}

}

