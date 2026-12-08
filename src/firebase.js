import { initializeApp } from "firebase/app";
import { getAuth } from "firebase/auth";

const firebaseConfig = {
  apiKey: "AIzaSyAG19Pnhs_5o9sJIXH0JcHH5SWuP2dY838",
  authDomain: "db-erp-45207.firebaseapp.com",
  databaseURL: "https://db-erp-45207-default-rtdb.firebaseio.com",
  projectId: "db-erp-45207",
  storageBucket: "db-erp-45207.firebasestorage.app",
  messagingSenderId: "832440419418",
  appId: "1:832440419418:web:7bdca27fa74a079f96c463",
  measurementId: "G-DJNP2E0LT4"
};

const app = initializeApp(firebaseConfig);
export const auth = getAuth(app);
